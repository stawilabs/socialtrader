package handlers_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/handlers"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/pkg/chain"
	"github.com/stawilabs/socialtrader/pkg/connectserver"
)

const (
	bookAddr  = "0x2222222222222222222222222222222222222222"
	vaultAddr = "0x1111111111111111111111111111111111111111"
	usdcAddr  = "0x3333333333333333333333333333333333333333"
	wsAddr    = "0x4444444444444444444444444444444444444444"
)

type fakeCatalog struct{ markets map[string]*models.Market }

func (f *fakeCatalog) List(_ context.Context) ([]*models.Market, error) {
	out := make([]*models.Market, 0, len(f.markets))
	for _, m := range f.markets {
		out = append(out, m)
	}
	return out, nil
}

func (f *fakeCatalog) Get(_ context.Context, id string) (*models.Market, error) {
	m, ok := f.markets[id]
	if !ok {
		return nil, fmt.Errorf("%w: market %s", business.ErrNotFound, id)
	}
	return m, nil
}

type fakeBook struct {
	snap  chain.BookSnapshot
	block uint64
	err   error
}

func (f *fakeBook) TopOfBook(_ context.Context, _ uint8) (chain.BookSnapshot, error) {
	return f.snap, f.err
}
func (f *fakeBook) BalanceOf(_ context.Context, _, _ string) (chain.Balance, error) {
	return chain.Balance{Free: "1"}, f.err
}
func (f *fakeBook) CheckSolvency(_ context.Context, token string) (chain.SolvencyReport, error) {
	return chain.SolvencyReport{Token: token, OK: true}, f.err
}
func (f *fakeBook) BlockNumber(_ context.Context) (uint64, error) { return f.block, f.err }

func testAddrs() chain.Addresses {
	return chain.Addresses{ChainID: 14601, Network: "sonic-testnet", Contracts: map[string]string{
		"AssetVault": vaultAddr, "OrderBook": bookAddr, "USDC": usdcAddr, "wS": wsAddr}}
}

func sUSDC() *models.Market {
	m := &models.Market{Symbol: "S/USDC", MarketID: "0xm", Base: wsAddr, Quote: usdcAddr, OrderBook: bookAddr,
		BaseSymbol: "wS", QuoteSymbol: "USDC", BaseDecimals: 18, QuoteDecimals: 6, Active: true}
	m.ID = "S_USDC"
	return m
}

type clients struct {
	markets socialtraderv1connect.MarketServiceClient
	trading socialtraderv1connect.TradingServiceClient
}

func serve(t *testing.T, readers map[string]business.BookReader) clients {
	t.Helper()
	catalog := &fakeCatalog{markets: map[string]*models.Market{"S_USDC": sUSDC()}}
	preparer, err := chain.NewPreparer(testAddrs())
	require.NoError(t, err)
	trading := business.NewTradingService(catalog, testAddrs(), preparer, readers)

	server := connect.NewServer(connectserver.ErrorInterceptor())
	socialtraderv1connect.RegisterMarketServiceHandler(server, handlers.NewMarketsServer(catalog, trading))
	socialtraderv1connect.RegisterTradingServiceHandler(server, handlers.NewTradingServer(trading))
	mux := http.NewServeMux()
	connectserver.Mount(mux, server, connectserver.SocialTrader())
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cli := connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL))
	return clients{
		markets: socialtraderv1connect.NewMarketServiceClient(cli),
		trading: socialtraderv1connect.NewTradingServiceClient(cli),
	}
}

func TestMarketsHandler_GetBookRoundTrip(t *testing.T) {
	snap := chain.BookSnapshot{BestBid: "1900000", BestAsk: "2000000", LastTradePrice: "1950000",
		Bids: []chain.BookLevel{{Price: "1900000", Size: "5"}}, Asks: []chain.BookLevel{{Price: "2000000", Size: "3"}}}
	c := serve(t, map[string]business.BookReader{"S_USDC": &fakeBook{snap: snap, block: 123}})

	res, err := c.markets.GetBook(t.Context(), &socialtraderv1.GetBookRequest{MarketId: "S_USDC"})
	require.NoError(t, err)
	require.Equal(t, "1950000", res.GetLastTradePrice())
	require.Equal(t, uint64(123), res.GetAsOfBlock())
	require.Len(t, res.GetBids(), 1)
	require.Equal(t, "5", res.GetBids()[0].GetSize())
	require.Len(t, res.GetAsks(), 1)

	list, err := c.markets.ListMarkets(t.Context(), &socialtraderv1.ListMarketsRequest{})
	require.NoError(t, err)
	require.Len(t, list.GetMarkets(), 1)
	require.Equal(t, "S_USDC", list.GetMarkets()[0].GetId())
	require.Equal(t, uint32(18), list.GetMarkets()[0].GetBaseDecimals())
}

func TestMarketsHandler_ErrorCodes(t *testing.T) {
	tests := []struct {
		name    string
		readers map[string]business.BookReader
		market  string
		want    connect.Code
	}{
		{"unknown market", nil, "NOPE", connect.CodeNotFound},
		{"reader missing", nil, "S_USDC", connect.CodeUnavailable},
		{"chain error", map[string]business.BookReader{"S_USDC": &fakeBook{err: errors.New("boom")}},
			"S_USDC", connect.CodeUnavailable},
		{"empty market id", nil, "", connect.CodeInvalidArgument},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := serve(t, tc.readers)
			_, err := c.markets.GetBook(t.Context(), &socialtraderv1.GetBookRequest{MarketId: tc.market})
			require.Equal(t, tc.want, connect.CodeOf(err), "got %v", err)
		})
	}
}

func TestTradingHandler_PrepareTxReportsReason(t *testing.T) {
	c := serve(t, nil)
	_, err := c.trading.PrepareTx(t.Context(), &socialtraderv1.PrepareTxRequest{Intent: "deposit",
		Params: map[string]string{"token": usdcAddr, "amount": "lots"}})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	var ce *connect.Error
	require.ErrorAs(t, err, &ce)
	require.Contains(t, ce.Message(), "amount", "no more opaque 'prepare failed'")

	tx, err := c.trading.PrepareTx(t.Context(), &socialtraderv1.PrepareTxRequest{Intent: "approve",
		Params: map[string]string{"symbol": "USDC", "amount": "5"}})
	require.NoError(t, err)
	require.Equal(t, usdcAddr, tx.GetTo())
	require.Equal(t, int64(14601), tx.GetChainId())
}
