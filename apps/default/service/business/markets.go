package business

import (
	"context"
	"fmt"
	"strings"

	"github.com/pitabwire/frame/v3/data"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// MarketCatalog is what the trading and pool services need from markets.
type MarketCatalog interface {
	List(ctx context.Context) ([]*models.Market, error)
	Get(ctx context.Context, id string) (*models.Market, error)
}

// MarketService is the market catalog, loaded from the deploy artifact into
// Postgres at start.
type MarketService struct {
	repo repository.MarketRepository
}

// NewMarketService creates the market service.
func NewMarketService(repo repository.MarketRepository) *MarketService {
	return &MarketService{repo: repo}
}

// LoadFromAddresses upserts every market in the deploy artifact.
func (s *MarketService) LoadFromAddresses(ctx context.Context, addrs chain.Addresses) error {
	for id, m := range addrs.Markets {
		market := marketFromAddresses(id, m, addrs)
		if err := s.repo.Upsert(ctx, market); err != nil {
			return fmt.Errorf("upsert market %s: %w", id, err)
		}
	}
	return nil
}

// List returns the active markets.
func (s *MarketService) List(ctx context.Context) ([]*models.Market, error) {
	list, err := s.repo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list markets: %w", err)
	}
	return list, nil
}

// Get returns an active market by id; ErrNotFound otherwise.
func (s *MarketService) Get(ctx context.Context, id string) (*models.Market, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: market id is required", ErrValidation)
	}
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return nil, fmt.Errorf("%w: market %s", ErrNotFound, id)
		}
		return nil, fmt.Errorf("get market %s: %w", id, err)
	}
	if !m.Active {
		return nil, fmt.Errorf("%w: market %s is inactive", ErrNotFound, id)
	}
	return m, nil
}

// Token metadata of the tokens the deploy artifact names by symbol.
var tokenDecimals = map[string]uint8{"USDC": 6, "WS": 18, "S": 18, "WETH": 18}

// marketFromAddresses maps a deploy artifact market onto the catalog model.
// Token fields may be a symbol naming a contract in the artifact or an address.
func marketFromAddresses(id string, m chain.Market, a chain.Addresses) *models.Market {
	baseSym, base := resolveToken(m.Base, a)
	quoteSym, quote := resolveToken(m.Quote, a)
	book := m.OrderBook
	if book == "" {
		book = a.Contracts["OrderBook"]
	}
	market := &models.Market{
		Symbol:        strings.ReplaceAll(id, "_", "/"),
		MarketID:      strings.ToLower(m.MarketID),
		Base:          base,
		Quote:         quote,
		OrderBook:     book,
		BaseSymbol:    baseSym,
		QuoteSymbol:   quoteSym,
		BaseDecimals:  decimalsFor(baseSym, 18),
		QuoteDecimals: decimalsFor(quoteSym, 6),
		LotSize:       "10000000000000000",
		MinNotional:   "1000000",
		TakerFeeBps:   10,
		Active:        true,
	}
	market.ID = id
	return market
}

func resolveToken(ref string, a chain.Addresses) (symbol, address string) {
	if addr, ok := a.Contracts[ref]; ok {
		return ref, addr
	}
	for sym, addr := range a.Contracts {
		if strings.EqualFold(addr, ref) {
			return sym, addr
		}
	}
	return ref, ref
}

func decimalsFor(symbol string, fallback uint8) uint8 {
	if d, ok := tokenDecimals[strings.ToUpper(symbol)]; ok {
		return d
	}
	return fallback
}
