package repository

import (
	"context"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm/clause"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
)

// MarketRepository is the market catalog.
type MarketRepository interface {
	datastore.BaseRepository[*models.Market]
	// Upsert inserts or replaces a market by id.
	Upsert(ctx context.Context, m *models.Market) error
	// ListActive returns active markets ordered by id.
	ListActive(ctx context.Context) ([]*models.Market, error)
	// GetByMarketID returns the market by its on-chain bytes32 id.
	GetByMarketID(ctx context.Context, marketID string) (*models.Market, error)
}

type marketRepository struct {
	datastore.BaseRepository[*models.Market]
}

// NewMarketRepository creates a market repository.
func NewMarketRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) MarketRepository {
	return &marketRepository{
		BaseRepository: datastore.NewBaseRepository[*models.Market](
			ctx, dbPool, workMan, func() *models.Market { return &models.Market{} },
		),
	}
}

func (r *marketRepository) Upsert(ctx context.Context, m *models.Market) error {
	m.GenID(ctx)
	return r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"symbol", "market_id", "base", "quote", "order_book", "base_symbol", "quote_symbol",
			"base_decimals", "quote_decimals", "lot_size", "min_notional", "taker_fee_bps", "active", colModifiedAt,
		}),
	}).Create(m).Error
}

func (r *marketRepository) ListActive(ctx context.Context) ([]*models.Market, error) {
	var rows []*models.Market
	err := r.Pool().DB(ctx, true).Where("active = ?", true).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *marketRepository) GetByMarketID(ctx context.Context, marketID string) (*models.Market, error) {
	var row models.Market
	err := r.Pool().DB(ctx, true).Where("market_id = ?", lowerAddr(marketID)).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}
