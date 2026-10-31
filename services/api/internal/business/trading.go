package business

import (
	"context"
	"fmt"
	"strings"

	"github.com/stawilabs/socialtrader/services/api/internal/chain"
	"github.com/stawilabs/socialtrader/services/api/internal/models"
	"github.com/stawilabs/socialtrader/services/api/internal/obs"
	"github.com/stawilabs/socialtrader/services/api/internal/platform"
	"github.com/stawilabs/socialtrader/services/api/internal/repository"
)

// TradingService orchestrates book reads, portfolio, and prepare-tx for any market.
type TradingService struct {
	markets  *MarketService
	addrs    chain.Addresses
	preparer *chain.Preparer
	readers  map[string]*chain.Reader
	plat     platform.Bundle
	metrics  *obs.Metrics
}

func NewTradingService(
	markets *MarketService,
	addrs chain.Addresses,
	preparer *chain.Preparer,
	readers map[string]*chain.Reader,
	plat platform.Bundle,
) *TradingService {
	if readers == nil {
		readers = map[string]*chain.Reader{}
	}
	return &TradingService{
		markets:  markets,
		addrs:    addrs,
		preparer: preparer,
		readers:  readers,
		plat:     plat,
	}
}

func (s *TradingService) SetMetrics(m *obs.Metrics) { s.metrics = m }

func (s *TradingService) readerFor(marketPathID string) (*chain.Reader, error) {
	r := s.readers[marketPathID]
	if r == nil {
		// NEVER fall back to another market — wrong book is a integrity failure.
		return nil, fmt.Errorf("chain reader not configured for market %s", marketPathID)
	}
	return r, nil
}

func (s *TradingService) Book(ctx context.Context, marketPathID string) (chain.BookSnapshot, error) {
	if _, err := s.markets.Get(ctx, marketPathID); err != nil {
		return chain.BookSnapshot{}, err
	}
	r, err := s.readerFor(marketPathID)
	if err != nil {
		if s.metrics != nil {
			s.metrics.IncBookReadError()
		}
		return chain.BookSnapshot{}, err
	}
	snap, err := r.TopOfBook(ctx, 15)
	if err != nil {
		if s.metrics != nil {
			s.metrics.IncBookReadError()
			s.metrics.IncChainRPCError()
		}
		return chain.BookSnapshot{}, fmt.Errorf("top of book: %w", err)
	}
	if s.metrics != nil {
		s.metrics.IncBookRead()
	}
	return snap, nil
}

func (s *TradingService) Portfolio(ctx context.Context, address string) (map[string]chain.Balance, error) {
	if !strings.HasPrefix(address, "0x") || len(address) != 42 {
		return nil, fmt.Errorf("invalid address")
	}
	// Prefer primary market reader; any configured reader can read the shared vault.
	var r *chain.Reader
	for _, id := range []string{"S_USDC"} {
		if rr := s.readers[id]; rr != nil {
			r = rr
			break
		}
	}
	if r == nil {
		for _, v := range s.readers {
			r = v
			break
		}
	}
	if r == nil {
		return nil, fmt.Errorf("chain reader not configured")
	}
	out := map[string]chain.Balance{}
	tokens := map[string]string{}
	list, _ := s.markets.List(ctx)
	for _, m := range list {
		if m.BaseSymbol != "" && m.Base != "" {
			tokens[m.BaseSymbol] = m.Base
		}
		if m.QuoteSymbol != "" && m.Quote != "" {
			tokens[m.QuoteSymbol] = m.Quote
		}
	}
	if usdc := s.addrs.Contracts["USDC"]; usdc != "" {
		tokens["USDC"] = usdc
	}
	if ws := s.addrs.Contracts["wS"]; ws != "" {
		tokens["wS"] = ws
	}
	for sym, addr := range tokens {
		b, err := r.BalanceOf(ctx, address, addr)
		if err != nil {
			if s.metrics != nil {
				s.metrics.IncChainRPCError()
			}
			continue
		}
		out[sym] = b
	}
	return out, nil
}

// Prepare builds non-custodial calldata; market-aware for place intents.
func (s *TradingService) Prepare(ctx context.Context, intent string, params map[string]string) (chain.PreparedTx, error) {
	_ = ctx
	if params == nil {
		params = map[string]string{}
	}
	if intent == "place_limit" || intent == "place_ioc" || intent == "cancel" {
		mid := params["market"]
		if mid == "" {
			mid = params["market_id"]
		}
		if mid == "" {
			mid = "S_USDC"
		}
		m, err := s.markets.Get(ctx, mid)
		if err != nil {
			if s.metrics != nil {
				s.metrics.IncPrepareErr()
			}
			return chain.PreparedTx{}, err
		}
		params["order_book"] = m.OrderBook
		params["market"] = m.ID
	}
	if s.preparer == nil {
		if s.metrics != nil {
			s.metrics.IncPrepareErr()
		}
		return chain.PreparedTx{}, fmt.Errorf("preparer not configured")
	}
	tx, err := s.preparer.Prepare(chain.PrepareRequest{Intent: intent, Params: params})
	if err != nil {
		if s.metrics != nil {
			s.metrics.IncPrepareErr()
		}
		return chain.PreparedTx{}, fmt.Errorf("prepare: %w", err)
	}
	if s.metrics != nil {
		s.metrics.IncPrepareOK()
	}
	return tx, nil
}

// Solvency checks vault accounting for known tokens via any reader.
func (s *TradingService) Solvency(ctx context.Context) ([]chain.SolvencyReport, error) {
	var r *chain.Reader
	for _, v := range s.readers {
		r = v
		break
	}
	if r == nil {
		return nil, fmt.Errorf("chain reader not configured")
	}
	tokens := map[string]string{}
	if u := s.addrs.Contracts["USDC"]; u != "" {
		tokens["USDC"] = u
	}
	if w := s.addrs.Contracts["wS"]; w != "" {
		tokens["wS"] = w
	}
	var out []chain.SolvencyReport
	for sym, addr := range tokens {
		rep, err := r.CheckSolvency(ctx, addr)
		if err != nil {
			if s.metrics != nil {
				s.metrics.IncChainRPCError()
				s.metrics.IncSolvencyFail()
			}
			return nil, fmt.Errorf("solvency %s: %w", sym, err)
		}
		rep.Token = sym + ":" + addr
		if rep.OK {
			if s.metrics != nil {
				s.metrics.IncSolvencyOK()
			}
		} else if s.metrics != nil {
			s.metrics.IncSolvencyFail()
		}
		out = append(out, rep)
	}
	return out, nil
}

func (s *TradingService) MarketSnapshot(ctx context.Context, id string) (*models.Market, chain.BookSnapshot, error) {
	m, err := s.markets.Get(ctx, id)
	if err != nil {
		return nil, chain.BookSnapshot{}, err
	}
	book, err := s.Book(ctx, id)
	if err != nil {
		return m, chain.BookSnapshot{}, err
	}
	return m, book, nil
}

// AnyReaderBlock returns chain head from first available reader.
func (s *TradingService) AnyReaderBlock(ctx context.Context) (uint64, error) {
	for _, r := range s.readers {
		return r.BlockNumber(ctx)
	}
	return 0, fmt.Errorf("no readers")
}

var _ = repository.ErrNotFound
