package business

import (
	"context"
	"fmt"

	"github.com/stawilabs/socialtrader/services/api/internal/models"
	"github.com/stawilabs/socialtrader/services/api/internal/platform"
	"github.com/stawilabs/socialtrader/services/api/internal/repository"
)

// MarketService is multi-market catalog orchestration.
type MarketService struct {
	repo     repository.MarketRepository
	platform platform.Bundle
}

func NewMarketService(repo repository.MarketRepository, plat platform.Bundle) *MarketService {
	return &MarketService{repo: repo, platform: plat}
}

func (s *MarketService) List(ctx context.Context) ([]models.Market, error) {
	list, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list markets: %w", err)
	}
	// Only active for public API unless admin
	out := make([]models.Market, 0, len(list))
	for _, m := range list {
		if m.Active {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *MarketService) Get(ctx context.Context, id string) (*models.Market, error) {
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get market: %w", err)
	}
	if !m.Active {
		return nil, fmt.Errorf("market inactive: %w", repository.ErrNotFound)
	}
	return m, nil
}

// RegisterLocal adds a market from ops/config (extensibility without redeploy).
func (s *MarketService) RegisterLocal(ctx context.Context, m models.Market) error {
	if m.ID == "" || m.OrderBook == "" {
		return fmt.Errorf("id and order_book required")
	}
	if m.Symbol == "" {
		m.Symbol = m.ID
	}
	m.Active = true
	if err := s.repo.Upsert(ctx, m); err != nil {
		return fmt.Errorf("upsert market: %w", err)
	}
	return nil
}
