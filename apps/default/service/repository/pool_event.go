package repository

import (
	"context"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm/clause"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
)

// PoolEventRepository is the inbox of decoded pool logs.
type PoolEventRepository interface {
	datastore.BaseRepository[*models.PoolEvent]
	// InsertIfNew records the event once by event_key; it reports whether it was new.
	InsertIfNew(ctx context.Context, e *models.PoolEvent) (bool, error)
	// DeleteFromBlock removes every event at or after block (reorg rewind).
	DeleteFromBlock(ctx context.Context, block uint64) error
	ListByPool(ctx context.Context, poolAddress string, limit int) ([]*models.PoolEvent, error)
}

type poolEventRepository struct {
	datastore.BaseRepository[*models.PoolEvent]
}

// NewPoolEventRepository creates a pool event repository.
func NewPoolEventRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) PoolEventRepository {
	return &poolEventRepository{
		BaseRepository: datastore.NewBaseRepository[*models.PoolEvent](
			ctx, dbPool, workMan, func() *models.PoolEvent { return &models.PoolEvent{} },
		),
	}
}

func (r *poolEventRepository) InsertIfNew(ctx context.Context, e *models.PoolEvent) (bool, error) {
	e.PoolAddress = lowerAddr(e.PoolAddress)
	e.GenID(ctx)
	res := r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_key"}},
		DoNothing: true,
	}).Create(e)
	return res.RowsAffected == 1, res.Error
}

func (r *poolEventRepository) DeleteFromBlock(ctx context.Context, block uint64) error {
	// Hard delete: the rows are re-indexed under the same event keys.
	return r.Pool().DB(ctx, false).Unscoped().Where("block >= ?", block).Delete(&models.PoolEvent{}).Error
}

func (r *poolEventRepository) ListByPool(ctx context.Context, poolAddress string, limit int) ([]*models.PoolEvent, error) {
	var rows []*models.PoolEvent
	err := r.Pool().DB(ctx, true).Where("pool_address = ?", lowerAddr(poolAddress)).
		Order("block DESC, log_index DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// NavSnapshotRepository stores a pool's NAV per block.
type NavSnapshotRepository interface {
	datastore.BaseRepository[*models.NavSnapshot]
	// InsertIfNew records one snapshot per (pool, block); it reports whether it was new.
	InsertIfNew(ctx context.Context, s *models.NavSnapshot) (bool, error)
	DeleteFromBlock(ctx context.Context, block uint64) error
	// Series returns snapshots from fromBlock onwards in block order, at most limit.
	Series(ctx context.Context, poolAddress string, fromBlock uint64, limit int) ([]*models.NavSnapshot, error)
	// Latest returns the newest snapshot of a pool.
	Latest(ctx context.Context, poolAddress string) (*models.NavSnapshot, error)
}

type navSnapshotRepository struct {
	datastore.BaseRepository[*models.NavSnapshot]
}

// NewNavSnapshotRepository creates a NAV snapshot repository.
func NewNavSnapshotRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) NavSnapshotRepository {
	return &navSnapshotRepository{
		BaseRepository: datastore.NewBaseRepository[*models.NavSnapshot](
			ctx, dbPool, workMan, func() *models.NavSnapshot { return &models.NavSnapshot{} },
		),
	}
}

func (r *navSnapshotRepository) Create(ctx context.Context, s *models.NavSnapshot) error {
	s.PoolAddress = lowerAddr(s.PoolAddress)
	return r.BaseRepository.Create(ctx, s)
}

func (r *navSnapshotRepository) InsertIfNew(ctx context.Context, s *models.NavSnapshot) (bool, error) {
	s.PoolAddress = lowerAddr(s.PoolAddress)
	s.GenID(ctx)
	res := r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "pool_address"}, {Name: "block"}},
		DoNothing: true,
	}).Create(s)
	return res.RowsAffected == 1, res.Error
}

func (r *navSnapshotRepository) DeleteFromBlock(ctx context.Context, block uint64) error {
	return r.Pool().DB(ctx, false).Unscoped().Where("block >= ?", block).Delete(&models.NavSnapshot{}).Error
}

func (r *navSnapshotRepository) Series(
	ctx context.Context, poolAddress string, fromBlock uint64, limit int,
) ([]*models.NavSnapshot, error) {
	var rows []*models.NavSnapshot
	err := r.Pool().DB(ctx, true).Where("pool_address = ? AND block >= ?", lowerAddr(poolAddress), fromBlock).
		Order("block ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *navSnapshotRepository) Latest(ctx context.Context, poolAddress string) (*models.NavSnapshot, error) {
	var row models.NavSnapshot
	err := r.Pool().DB(ctx, true).Where("pool_address = ?", lowerAddr(poolAddress)).
		Order("block DESC").First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// FillRepository stores OrderMatched logs from every book.
type FillRepository interface {
	datastore.BaseRepository[*models.Fill]
	InsertIfNew(ctx context.Context, f *models.Fill) (bool, error)
	DeleteFromBlock(ctx context.Context, block uint64) error
	ListByMarket(ctx context.Context, marketID string, limit int) ([]*models.Fill, error)
	// ListByTrader returns fills where the wallet was maker or taker.
	ListByTrader(ctx context.Context, wallet string, limit int) ([]*models.Fill, error)
}

type fillRepository struct {
	datastore.BaseRepository[*models.Fill]
}

// NewFillRepository creates a fill repository.
func NewFillRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) FillRepository {
	return &fillRepository{
		BaseRepository: datastore.NewBaseRepository[*models.Fill](
			ctx, dbPool, workMan, func() *models.Fill { return &models.Fill{} },
		),
	}
}

func (r *fillRepository) InsertIfNew(ctx context.Context, f *models.Fill) (bool, error) {
	f.Maker, f.Taker, f.MarketID = lowerAddr(f.Maker), lowerAddr(f.Taker), lowerAddr(f.MarketID)
	f.GenID(ctx)
	res := r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_key"}},
		DoNothing: true,
	}).Create(f)
	return res.RowsAffected == 1, res.Error
}

func (r *fillRepository) DeleteFromBlock(ctx context.Context, block uint64) error {
	return r.Pool().DB(ctx, false).Unscoped().Where("block >= ?", block).Delete(&models.Fill{}).Error
}

func (r *fillRepository) ListByMarket(ctx context.Context, marketID string, limit int) ([]*models.Fill, error) {
	var rows []*models.Fill
	err := r.Pool().DB(ctx, true).Where("market_id = ?", lowerAddr(marketID)).
		Order("block DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *fillRepository) ListByTrader(ctx context.Context, wallet string, limit int) ([]*models.Fill, error) {
	var rows []*models.Fill
	w := lowerAddr(wallet)
	err := r.Pool().DB(ctx, true).Where("maker = ? OR taker = ?", w, w).
		Order("block DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// IndexCursorRepository remembers where each indexer stream stopped.
type IndexCursorRepository interface {
	datastore.BaseRepository[*models.IndexCursor]
	// Get returns the cursor, or (0, "") when the stream has never run.
	Get(ctx context.Context, name string) (uint64, string, error)
	Set(ctx context.Context, name string, block uint64, hash string) error
}

type indexCursorRepository struct {
	datastore.BaseRepository[*models.IndexCursor]
}

// NewIndexCursorRepository creates an index cursor repository.
func NewIndexCursorRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) IndexCursorRepository {
	return &indexCursorRepository{
		BaseRepository: datastore.NewBaseRepository[*models.IndexCursor](
			ctx, dbPool, workMan, func() *models.IndexCursor { return &models.IndexCursor{} },
		),
	}
}

func (r *indexCursorRepository) Get(ctx context.Context, name string) (uint64, string, error) {
	var row models.IndexCursor
	err := r.Pool().DB(ctx, true).Where("name = ?", name).First(&row).Error
	if err != nil {
		if r.Pool().DB(ctx, true).Where("name = ?", name).Limit(1).Find(&[]models.IndexCursor{}).RowsAffected == 0 {
			return 0, "", nil
		}
		return 0, "", err
	}
	return row.Block, row.BlockHash, nil
}

func (r *indexCursorRepository) Set(ctx context.Context, name string, block uint64, hash string) error {
	row := &models.IndexCursor{Name: name, Block: block, BlockHash: hash}
	row.GenID(ctx)
	return r.Pool().DB(ctx, false).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "name"}},
		DoUpdates: clause.AssignmentColumns([]string{colBlock, "block_hash", colModifiedAt}),
	}).Create(row).Error
}
