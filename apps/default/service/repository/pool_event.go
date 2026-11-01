package repository

import (
	"context"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"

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
	return insertEventIfNew(ctx, r.Pool().DB(ctx, false), e)
}

func (r *poolEventRepository) DeleteFromBlock(ctx context.Context, block uint64) error {
	return deleteFromBlock(r.Pool().DB(ctx, false), block, &models.PoolEvent{})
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
	// Series returns the latest `limit` snapshots at or after fromBlock, in
	// ascending block order, so a long history never hides the present.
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
	return insertNavIfNew(ctx, r.Pool().DB(ctx, false), s)
}

func (r *navSnapshotRepository) DeleteFromBlock(ctx context.Context, block uint64) error {
	return deleteFromBlock(r.Pool().DB(ctx, false), block, &models.NavSnapshot{})
}

func (r *navSnapshotRepository) Series(
	ctx context.Context, poolAddress string, fromBlock uint64, limit int,
) ([]*models.NavSnapshot, error) {
	var rows []*models.NavSnapshot
	err := r.Pool().DB(ctx, true).Where("pool_address = ? AND block >= ?", lowerAddr(poolAddress), fromBlock).
		Order("block DESC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, nil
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
	return insertFillIfNew(ctx, r.Pool().DB(ctx, false), f)
}

func (r *fillRepository) DeleteFromBlock(ctx context.Context, block uint64) error {
	return deleteFromBlock(r.Pool().DB(ctx, false), block, &models.Fill{})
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
	return setCursor(ctx, r.Pool().DB(ctx, false), name, block, hash)
}
