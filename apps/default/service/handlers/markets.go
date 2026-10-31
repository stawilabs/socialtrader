package handlers

import (
	"context"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// MarketsServer serves MarketService.
type MarketsServer struct {
	markets business.MarketCatalog
	trading *business.TradingService

	socialtraderv1connect.UnimplementedMarketServiceHandler
}

// NewMarketsServer creates the MarketService handler.
func NewMarketsServer(markets business.MarketCatalog, trading *business.TradingService) *MarketsServer {
	return &MarketsServer{markets: markets, trading: trading}
}

// ListMarkets returns the active markets.
func (s *MarketsServer) ListMarkets(
	ctx context.Context, _ *socialtraderv1.ListMarketsRequest,
) (*socialtraderv1.ListMarketsResponse, error) {
	list, err := s.markets.List(ctx)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*socialtraderv1.Market, 0, len(list))
	for _, m := range list {
		out = append(out, marketToAPI(m))
	}
	return &socialtraderv1.ListMarketsResponse{Markets: out}, nil
}

// GetBook returns the top of book as of a block.
func (s *MarketsServer) GetBook(
	ctx context.Context, req *socialtraderv1.GetBookRequest,
) (*socialtraderv1.GetBookResponse, error) {
	if req.GetMarketId() == "" {
		return nil, invalidArgument("market_id is required")
	}
	snap, block, err := s.trading.Book(ctx, req.GetMarketId())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &socialtraderv1.GetBookResponse{
		Bids:           levelsToAPI(snap.Bids),
		Asks:           levelsToAPI(snap.Asks),
		LastTradePrice: snap.LastTradePrice,
		BestBid:        snap.BestBid,
		BestAsk:        snap.BestAsk,
		AsOfBlock:      block,
	}, nil
}

func levelsToAPI(levels []chain.BookLevel) []*socialtraderv1.BookLevel {
	out := make([]*socialtraderv1.BookLevel, 0, len(levels))
	for _, l := range levels {
		out = append(out, &socialtraderv1.BookLevel{Price: l.Price, Size: l.Size})
	}
	return out
}

func marketToAPI(m *models.Market) *socialtraderv1.Market {
	return &socialtraderv1.Market{
		Id:            m.GetID(),
		Symbol:        m.Symbol,
		MarketId:      m.MarketID,
		Base:          m.Base,
		Quote:         m.Quote,
		OrderBook:     m.OrderBook,
		BaseSymbol:    m.BaseSymbol,
		QuoteSymbol:   m.QuoteSymbol,
		BaseDecimals:  uint32(m.BaseDecimals),
		QuoteDecimals: uint32(m.QuoteDecimals),
		LotSize:       m.LotSize,
		MinNotional:   m.MinNotional,
		TakerFeeBps:   uint32(m.TakerFeeBps),
		Active:        m.Active,
	}
}
