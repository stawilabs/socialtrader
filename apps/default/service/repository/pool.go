package repository

import (
	"context"
	"time"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm/clause"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
)

// PoolRepository stores the pools the indexer knows.
type PoolRepository interface {
	datastore.BaseRepository[*models.Pool]
	// Upsert inserts a pool or refreshes its mutable fields (leader, fee,
	// cap, paused) by address.
	Upsert(ctx context.Context, p *models.Pool) error
	GetByAddress(ctx context.Context, address string) (*models.Pool, error)
	GetByRoomRef(ctx context.Context, roomRef string) (*models.Pool, error)
	// ListActive returns every pool ordered by creation block.
	ListActive(ctx context.Context) ([]*models.Pool, error)
	// SetNavCardAt records when a pool_nav card was last posted.
	SetNavCardAt(ctx context.Context, address string, at time.Time) error
}

type poolRepository struct {
	datastore.BaseRepository[*models.Pool]
}

// NewPoolRepository creates a pool repository.
func NewPoolRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) PoolRepository {
	return &poolRepository{
		BaseRepository: datastore.NewBaseRepository[*models.Pool](
			ctx, dbPool, workMan, func() *models.Pool { return &models.Pool{} },
		),
	}
}

func (r *poolRepository) Upsert(ctx context.Context, p *models.Pool) error {
	p.Address = lowerAddr(p.Address)
	p.Leader = lowerAddr(p.Leader)
	p.GenID(ctx)
	return r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "address"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"leader", "performance_fee_bps", "min_leader_skin_bps", "max_tvl_quote", "paused", colModifiedAt,
		}),
	}).Create(p).Error
}

func (r *poolRepository) GetByAddress(ctx context.Context, address string) (*models.Pool, error) {
	var row models.Pool
	err := r.Pool().DB(ctx, true).Where("address = ?", lowerAddr(address)).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *poolRepository) GetByRoomRef(ctx context.Context, roomRef string) (*models.Pool, error) {
	var row models.Pool
	err := r.Pool().DB(ctx, true).Where("room_ref = ?", roomRef).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *poolRepository) ListActive(ctx context.Context) ([]*models.Pool, error) {
	var rows []*models.Pool
	err := r.Pool().DB(ctx, true).Order("created_block ASC, address ASC").Find(&rows).Error
	return rows, err
}

func (r *poolRepository) SetNavCardAt(ctx context.Context, address string, at time.Time) error {
	return r.Pool().DB(ctx, false).Table("pools").Where("address = ?", lowerAddr(address)).
		Updates(map[string]any{"last_nav_card_at": at, colModifiedAt: time.Now()}).Error
}

// PoolMembershipRepository stores each wallet's shares per pool.
type PoolMembershipRepository interface {
	datastore.BaseRepository[*models.PoolMembership]
	// Upsert replaces the wallet's row for the pool.
	Upsert(ctx context.Context, m *models.PoolMembership) error
	Get(ctx context.Context, poolAddress, wallet string) (*models.PoolMembership, error)
	ListByPool(ctx context.Context, poolAddress string) ([]*models.PoolMembership, error)
	// CountHolders counts wallets whose shares are above zero.
	CountHolders(ctx context.Context, poolAddress string) (int64, error)
}

type poolMembershipRepository struct {
	datastore.BaseRepository[*models.PoolMembership]
}

// NewPoolMembershipRepository creates a membership repository.
func NewPoolMembershipRepository(
	ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager,
) PoolMembershipRepository {
	return &poolMembershipRepository{
		BaseRepository: datastore.NewBaseRepository[*models.PoolMembership](
			ctx, dbPool, workMan, func() *models.PoolMembership { return &models.PoolMembership{} },
		),
	}
}

func (r *poolMembershipRepository) Upsert(ctx context.Context, m *models.PoolMembership) error {
	m.PoolAddress = lowerAddr(m.PoolAddress)
	m.Wallet = lowerAddr(m.Wallet)
	m.GenID(ctx)
	return r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "pool_address"}, {Name: "wallet"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"shares", "queued_shares", "cost_basis_quote", "last_block", colModifiedAt,
		}),
	}).Create(m).Error
}

func (r *poolMembershipRepository) Get(ctx context.Context, poolAddress, wallet string) (*models.PoolMembership, error) {
	var row models.PoolMembership
	err := r.Pool().DB(ctx, true).
		Where("pool_address = ? AND wallet = ?", lowerAddr(poolAddress), lowerAddr(wallet)).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *poolMembershipRepository) ListByPool(ctx context.Context, poolAddress string) ([]*models.PoolMembership, error) {
	var rows []*models.PoolMembership
	err := r.Pool().DB(ctx, true).Where("pool_address = ?", lowerAddr(poolAddress)).
		Order("wallet ASC").Find(&rows).Error
	return rows, err
}

func (r *poolMembershipRepository) CountHolders(ctx context.Context, poolAddress string) (int64, error) {
	var count int64
	err := r.Pool().DB(ctx, true).Model(&models.PoolMembership{}).
		Where("pool_address = ? AND shares <> '' AND shares <> '0'", lowerAddr(poolAddress)).Count(&count).Error
	return count, err
}
