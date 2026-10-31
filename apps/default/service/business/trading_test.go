package business_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

const (
	bookAddr  = "0x2222222222222222222222222222222222222222"
	vaultAddr = "0x1111111111111111111111111111111111111111"
	usdcAddr  = "0x3333333333333333333333333333333333333333"
	wsAddr    = "0x4444444444444444444444444444444444444444"
)

// fakeCatalog is an in-memory MarketCatalog.
type fakeCatalog struct {
	markets map[string]*models.Market
}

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

// fakeBook is a scripted BookReader.
type fakeBook struct {
	snap  chain.BookSnapshot
	block uint64
	err   error
}

func (f *fakeBook) TopOfBook(_ context.Context, _ uint8) (chain.BookSnapshot, error) {
	return f.snap, f.err
}

func (f *fakeBook) BalanceOf(_ context.Context, _, token string) (chain.Balance, error) {
	if f.err != nil {
		return chain.Balance{}, f.err
	}
	return chain.Balance{Free: "7", Reserved: "0", Claimable: "1"}, nil
}

func (f *fakeBook) CheckSolvency(_ context.Context, token string) (chain.SolvencyReport, error) {
	return chain.SolvencyReport{Token: token, Held: "10", TotalOwed: "10", OK: true}, f.err
}

func (f *fakeBook) BlockNumber(_ context.Context) (uint64, error) { return f.block, f.err }

func testAddrs() chain.Addresses {
	return chain.Addresses{ChainID: 14601, Network: "sonic-testnet", Contracts: map[string]string{
		"AssetVault": vaultAddr, "OrderBook": bookAddr, "USDC": usdcAddr, "wS": wsAddr,
	}}
}

func sUSDC() *models.Market {
	m := &models.Market{Symbol: "S/USDC", MarketID: "0xm", Base: wsAddr, Quote: usdcAddr, OrderBook: bookAddr,
		BaseSymbol: "wS", QuoteSymbol: "USDC", BaseDecimals: 18, QuoteDecimals: 6, Active: true}
	m.ID = "S_USDC"
	return m
}

func newTrading(t *testing.T, readers map[string]business.BookReader) *business.TradingService {
	t.Helper()
	preparer, err := chain.NewPreparer(testAddrs())
	require.NoError(t, err)
	return business.NewTradingService(&fakeCatalog{markets: map[string]*models.Market{"S_USDC": sUSDC()}},
		testAddrs(), preparer, readers)
}

func TestTrading_PrepareReturnsReasonOnBadAmount(t *testing.T) {
	svc := newTrading(t, nil)
	tests := []struct {
		name   string
		intent string
		params map[string]string
		want   string
	}{
		{"deposit missing amount", "deposit", map[string]string{"token": usdcAddr}, "amount"},
		{"deposit bad amount", "deposit", map[string]string{"token": usdcAddr, "amount": "ten"}, "amount"},
		{"limit bad price", "place_limit", map[string]string{"market": "S_USDC", "side": "buy", "price": "p",
			"base_amount": "1"}, "price"},
		{"unknown market", "place_limit", map[string]string{"market": "NOPE", "side": "buy", "price": "1",
			"base_amount": "1"}, "NOPE"},
		{"unknown intent", "teleport", nil, "teleport"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Prepare(t.Context(), tc.intent, tc.params)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want, "the reason must reach the caller")
			if tc.name == "unknown market" {
				require.ErrorIs(t, err, business.ErrNotFound)
			} else {
				require.ErrorIs(t, err, business.ErrValidation)
			}
		})
	}

	tx, err := svc.Prepare(t.Context(), "place_limit",
		map[string]string{"market": "S_USDC", "side": "sell", "price": "2000000", "base_amount": "1000"})
	require.NoError(t, err)
	require.Equal(t, bookAddr, tx.To, "orders go to the market's own book")
}

func TestTrading_BookFailsLoudWhenReaderMissing(t *testing.T) {
	svc := newTrading(t, nil)
	_, _, err := svc.Book(t.Context(), "S_USDC")
	require.ErrorIs(t, err, business.ErrChainUnavailable, "never an empty success")

	_, _, err = svc.Book(t.Context(), "NOPE")
	require.ErrorIs(t, err, business.ErrNotFound)

	broken := newTrading(t, map[string]business.BookReader{"S_USDC": &fakeBook{err: errors.New("rpc down")}})
	_, _, err = broken.Book(t.Context(), "S_USDC")
	require.ErrorIs(t, err, business.ErrChainUnavailable)
	require.Contains(t, err.Error(), "rpc down")
}

func TestTrading_BookReturnsSnapshotAndBlock(t *testing.T) {
	snap := chain.BookSnapshot{BestBid: "1", BestAsk: "2", LastTradePrice: "1",
		Bids: []chain.BookLevel{{Price: "1", Size: "5"}}}
	svc := newTrading(t, map[string]business.BookReader{"S_USDC": &fakeBook{snap: snap, block: 99}})
	got, block, err := svc.Book(t.Context(), "S_USDC")
	require.NoError(t, err)
	require.Equal(t, snap, got)
	require.Equal(t, uint64(99), block)
}

func TestTrading_PortfolioValidatesAddressAndReadsEveryToken(t *testing.T) {
	svc := newTrading(t, map[string]business.BookReader{"S_USDC": &fakeBook{block: 1}})
	_, err := svc.Portfolio(t.Context(), "0x12")
	require.ErrorIs(t, err, business.ErrValidation)

	balances, err := svc.Portfolio(t.Context(), "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")
	require.NoError(t, err)
	require.Len(t, balances, 2)
	symbols := map[string]bool{}
	for _, b := range balances {
		symbols[b.Symbol] = true
		require.Equal(t, "7", b.Balance.Free)
	}
	require.True(t, symbols["USDC"] && symbols["wS"])

	_, err = newTrading(t, nil).Portfolio(t.Context(), "0x70997970C51812dc3A010C7d01b50e0d17dc79C8")
	require.ErrorIs(t, err, business.ErrChainUnavailable)
}

func TestTrading_SolvencyReportsEveryToken(t *testing.T) {
	svc := newTrading(t, map[string]business.BookReader{"S_USDC": &fakeBook{}})
	reports, ok, err := svc.Solvency(t.Context())
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, reports, 2)
}
