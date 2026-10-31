package repository

import (
	"context"
	"fmt"
	"sync"

	"github.com/stawilabs/socialtrader/services/api/internal/chain"
	"github.com/stawilabs/socialtrader/services/api/internal/models"
)

// MarketRepository is the market catalog (config + future DB).
// Swap to datastore.BaseRepository when Frame/Postgres catalog is enabled.
type MarketRepository interface {
	List(ctx context.Context) ([]models.Market, error)
	GetByID(ctx context.Context, id string) (*models.Market, error)
	GetByMarketID(ctx context.Context, marketIDHex string) (*models.Market, error)
	Upsert(ctx context.Context, m models.Market) error
}

// MemoryMarketRepository is thread-safe in-memory catalog loaded from addresses.json.
type MemoryMarketRepository struct {
	mu   sync.RWMutex
	byID map[string]models.Market
}

func NewMemoryMarketRepository() *MemoryMarketRepository {
	return &MemoryMarketRepository{byID: make(map[string]models.Market)}
}

// LoadFromAddresses maps deploy artifact into domain markets.
func (r *MemoryMarketRepository) LoadFromAddresses(a chain.Addresses) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, m := range a.Markets {
		baseSym, quoteSym := "BASE", "QUOTE"
		baseDec, quoteDec := uint8(18), uint8(6)
		if id == "S_USDC" || id == "S/USDC" {
			baseSym, quoteSym = "wS", "USDC"
		}
		if m.Base == "wS" || m.Base == "S" {
			baseSym = "wS"
		}
		if m.Quote == "USDC" {
			quoteSym = "USDC"
		}
		// Resolve token addresses from contracts map when symbols used
		base := m.Base
		quote := m.Quote
		if a.Contracts != nil {
			if v, ok := a.Contracts[base]; ok && len(v) == 42 {
				base = v
			}
			if v, ok := a.Contracts["wS"]; ok && (m.Base == "wS" || m.Base == "S") {
				base = v
				baseSym = "wS"
			}
			if v, ok := a.Contracts["USDC"]; ok && (m.Quote == "USDC" || m.Quote == "") {
				quote = v
				quoteSym = "USDC"
			}
			if v, ok := a.Contracts[m.Base]; ok {
				base = v
			}
			if v, ok := a.Contracts[m.Quote]; ok {
				quote = v
			}
		}
		ob := m.OrderBook
		if ob == "" {
			ob = a.Contracts["OrderBook"]
		}
		r.byID[id] = models.Market{
			Symbol:          symbolFromID(id),
			ID:              id,
			MarketID:        m.MarketID,
			Base:            base,
			Quote:           quote,
			OrderBook:       ob,
			BaseSymbol:      baseSym,
			QuoteSymbol:     quoteSym,
			BaseDecimals:    baseDec,
			QuoteDecimals:   quoteDec,
			LotSize:         "10000000000000000",
			MinNotional:     "1000000",
			TakerFeeBps:     10,
			Active:          true,
			VerifiedListing: true,
			RiskLabel:       "spot",
		}
	}
}

func symbolFromID(id string) string {
	switch id {
	case "S_USDC":
		return "S/USDC"
	case "WETH_USDC":
		return "WETH/USDC"
	default:
		return id
	}
}

func (r *MemoryMarketRepository) List(ctx context.Context) ([]models.Market, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]models.Market, 0, len(r.byID))
	for _, m := range r.byID {
		out = append(out, m)
	}
	return out, nil
}

func (r *MemoryMarketRepository) GetByID(ctx context.Context, id string) (*models.Market, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.byID[id]
	if !ok {
		return nil, fmt.Errorf("market %s: %w", id, ErrNotFound)
	}
	cp := m
	return &cp, nil
}

func (r *MemoryMarketRepository) GetByMarketID(ctx context.Context, marketIDHex string) (*models.Market, error) {
	_ = ctx
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, m := range r.byID {
		if m.MarketID == marketIDHex {
			cp := m
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("market id %s: %w", marketIDHex, ErrNotFound)
}

func (r *MemoryMarketRepository) Upsert(ctx context.Context, m models.Market) error {
	_ = ctx
	r.mu.Lock()
	defer r.mu.Unlock()
	if m.ID == "" {
		return fmt.Errorf("market id required")
	}
	r.byID[m.ID] = m
	return nil
}

var ErrNotFound = fmt.Errorf("not found")
