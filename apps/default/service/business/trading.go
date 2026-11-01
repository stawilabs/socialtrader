package business

import (
	"context"
	"fmt"
	"sort"

	"github.com/ethereum/go-ethereum/common"

	"github.com/stawilabs/socialtrader/pkg/chain"
)

// BookReader reads one market's book and the shared vault. *chain.Reader
// satisfies it; tests script it.
type BookReader interface {
	TopOfBook(ctx context.Context, limit uint8) (chain.BookSnapshot, error)
	BalanceOf(ctx context.Context, user, token string) (chain.Balance, error)
	CheckSolvency(ctx context.Context, token string) (chain.SolvencyReport, error)
	BlockNumber(ctx context.Context) (uint64, error)
}

// TokenBalance is a wallet's vault balance in one token.
type TokenBalance struct {
	Symbol  string
	Token   string
	Balance chain.Balance
}

// TradingService reads books and portfolios and prepares trading calldata
// for any market.
type TradingService struct {
	markets  MarketCatalog
	addrs    chain.Addresses
	preparer *chain.Preparer
	readers  map[string]BookReader
}

// NewTradingService creates the trading service; readers are keyed by market id.
func NewTradingService(
	markets MarketCatalog,
	addrs chain.Addresses,
	preparer *chain.Preparer,
	readers map[string]BookReader,
) *TradingService {
	if readers == nil {
		readers = map[string]BookReader{}
	}
	return &TradingService{markets: markets, addrs: addrs, preparer: preparer, readers: readers}
}

// Addresses returns the deployment the service serves.
func (s *TradingService) Addresses() chain.Addresses { return s.addrs }

func (s *TradingService) readerFor(marketID string) (BookReader, error) {
	r := s.readers[marketID]
	if r == nil {
		// Never fall back to another market: the wrong book is an integrity failure.
		return nil, fmt.Errorf("%w: no chain reader configured for market %s", ErrChainUnavailable, marketID)
	}
	return r, nil
}

// anyReader returns any configured reader; the vault is shared across markets.
func (s *TradingService) anyReader() (BookReader, error) {
	ids := make([]string, 0, len(s.readers))
	for id := range s.readers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if r := s.readers[id]; r != nil {
			return r, nil
		}
	}
	return nil, fmt.Errorf("%w: no chain reader configured", ErrChainUnavailable)
}

// Book returns the top of book and the block it was read at.
func (s *TradingService) Book(ctx context.Context, marketID string) (chain.BookSnapshot, uint64, error) {
	if _, err := s.markets.Get(ctx, marketID); err != nil {
		return chain.BookSnapshot{}, 0, err
	}
	r, err := s.readerFor(marketID)
	if err != nil {
		return chain.BookSnapshot{}, 0, err
	}
	block, err := r.BlockNumber(ctx)
	if err != nil {
		return chain.BookSnapshot{}, 0, fmt.Errorf("%w: block number: %w", ErrChainUnavailable, err)
	}
	snap, err := r.TopOfBook(ctx, 15)
	if err != nil {
		return chain.BookSnapshot{}, 0, fmt.Errorf("%w: top of book: %w", ErrChainUnavailable, err)
	}
	return snap, block, nil
}

// Portfolio returns the wallet's vault balance in every known token.
func (s *TradingService) Portfolio(ctx context.Context, wallet string) ([]TokenBalance, error) {
	if !common.IsHexAddress(wallet) {
		return nil, fmt.Errorf("%w: wallet must be a 0x-prefixed 20-byte hex address", ErrValidation)
	}
	r, err := s.anyReader()
	if err != nil {
		return nil, err
	}
	tokens := s.knownTokens(ctx)
	out := make([]TokenBalance, 0, len(tokens))
	for _, tok := range tokens {
		b, err := r.BalanceOf(ctx, wallet, tok.Token)
		if err != nil {
			return nil, fmt.Errorf("%w: balance of %s: %w", ErrChainUnavailable, tok.Symbol, err)
		}
		tok.Balance = b
		out = append(out, tok)
	}
	return out, nil
}

// knownTokens lists the tokens of every market plus the artifact's named tokens.
func (s *TradingService) knownTokens(ctx context.Context) []TokenBalance {
	bySymbol := map[string]string{}
	if list, err := s.markets.List(ctx); err == nil {
		for _, m := range list {
			if m.BaseSymbol != "" && common.IsHexAddress(m.Base) {
				bySymbol[m.BaseSymbol] = m.Base
			}
			if m.QuoteSymbol != "" && common.IsHexAddress(m.Quote) {
				bySymbol[m.QuoteSymbol] = m.Quote
			}
		}
	}
	for _, sym := range []string{"USDC", "wS"} {
		if addr := s.addrs.Contracts[sym]; common.IsHexAddress(addr) {
			bySymbol[sym] = addr
		}
	}
	symbols := make([]string, 0, len(bySymbol))
	for sym := range bySymbol {
		symbols = append(symbols, sym)
	}
	sort.Strings(symbols)
	out := make([]TokenBalance, 0, len(symbols))
	for _, sym := range symbols {
		out = append(out, TokenBalance{Symbol: sym, Token: bySymbol[sym]})
	}
	return out
}

// KnownTokens lists the symbols of every token the service knows.
func (s *TradingService) KnownTokens(ctx context.Context) []string {
	tokens := s.knownTokens(ctx)
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, t.Symbol)
	}
	return out
}

// Prepare builds non-custodial calldata for an intent; market-aware for order
// intents. Validation failures carry the reason.
func (s *TradingService) Prepare(ctx context.Context, intent string, params map[string]string) (chain.PreparedTx, error) {
	if params == nil {
		params = map[string]string{}
	}
	switch intent {
	case "place_limit", "place_ioc", "cancel":
		mid := params["market"]
		if mid == "" {
			mid = params["market_id"]
		}
		if mid == "" {
			return chain.PreparedTx{}, fmt.Errorf("%w: market is required for %s", ErrValidation, intent)
		}
		m, err := s.markets.Get(ctx, mid)
		if err != nil {
			return chain.PreparedTx{}, err
		}
		params["order_book"] = m.OrderBook
		params["market"] = m.GetID()
	}
	if s.preparer == nil {
		return chain.PreparedTx{}, fmt.Errorf("%w: preparer not configured", ErrChainUnavailable)
	}
	tx, err := s.preparer.Prepare(chain.PrepareRequest{Intent: intent, Params: params})
	if err != nil {
		return chain.PreparedTx{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	return tx, nil
}

// Solvency compares vault holdings to liabilities for every known token; ok
// is false when any token is short.
func (s *TradingService) Solvency(ctx context.Context) ([]chain.SolvencyReport, bool, error) {
	r, err := s.anyReader()
	if err != nil {
		return nil, false, err
	}
	ok := true
	tokens := s.knownTokens(ctx)
	out := make([]chain.SolvencyReport, 0, len(tokens))
	for _, tok := range tokens {
		rep, err := r.CheckSolvency(ctx, tok.Token)
		if err != nil {
			return nil, false, fmt.Errorf("%w: solvency %s: %w", ErrChainUnavailable, tok.Symbol, err)
		}
		rep.Token = tok.Symbol + ":" + tok.Token
		ok = ok && rep.OK
		out = append(out, rep)
	}
	return out, ok, nil
}

// AnyReaderBlock returns the chain head from any configured reader.
func (s *TradingService) AnyReaderBlock(ctx context.Context) (uint64, error) {
	r, err := s.anyReader()
	if err != nil {
		return 0, err
	}
	n, err := r.BlockNumber(ctx)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrChainUnavailable, err)
	}
	return n, nil
}
