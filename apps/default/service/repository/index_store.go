package repository

import (
	"context"
	"time"

	"github.com/pitabwire/frame/v3/datastore/pool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
)

// IndexWriter is every write the indexer makes, bound to one transaction so a
// batch of chain events and the state derived from it commit or roll back
// together.
type IndexWriter interface {
	UpsertPool(ctx context.Context, p *models.Pool) error
	// OrphanPool hides one pool and drops its room trust (room collision loser).
	OrphanPool(ctx context.Context, address string) error
	// OrphanPoolsCreatedFrom hides pools created at or after block instead of
	// deleting them, so a verified room binding survives the re-index.
	OrphanPoolsCreatedFrom(ctx context.Context, block uint64) error
	UpsertMembership(ctx context.Context, m *models.PoolMembership) error
	DeleteMembershipsFrom(ctx context.Context, block uint64) error
	InsertEventIfNew(ctx context.Context, e *models.PoolEvent) (bool, error)
	DeleteEventsFrom(ctx context.Context, block uint64) error
	InsertNavIfNew(ctx context.Context, s *models.NavSnapshot) (bool, error)
	DeleteNavsFrom(ctx context.Context, block uint64) error
	InsertFillIfNew(ctx context.Context, f *models.Fill) (bool, error)
	DeleteFillsFrom(ctx context.Context, block uint64) error
	SetCursor(ctx context.Context, name string, block uint64, hash string) error

	// Reads a rewind makes on the same (primary) handle as its deletes, so
	// a lagging replica can never hide a row that is about to be removed.
	// PoolsTouchedFrom lists the pools with an event at or after block.
	PoolsTouchedFrom(ctx context.Context, block uint64) ([]string, error)
	// MembershipsTouchedFrom lists memberships last changed at or after block.
	MembershipsTouchedFrom(ctx context.Context, block uint64) ([]*models.PoolMembership, error)
}

// BlockHash is a block the indexer stored rows from and the hash it saw.
type BlockHash struct {
	Block uint64
	Hash  string
}

// IndexStore runs the indexer's writes transactionally.
type IndexStore interface {
	// Transaction runs fn in one database transaction on the primary.
	Transaction(ctx context.Context, fn func(ctx context.Context, w IndexWriter) error) error
	// StoredBlockHashes lists, newest first, the blocks below `below` that
	// events, snapshots or fills were stored from, with the hash they carried.
	StoredBlockHashes(ctx context.Context, below uint64, limit int) ([]BlockHash, error)
}

type indexStore struct {
	pool pool.Pool
}

// NewIndexStore creates the indexer's transactional store.
func NewIndexStore(dbPool pool.Pool) IndexStore {
	return &indexStore{pool: dbPool}
}

func (s *indexStore) Transaction(ctx context.Context, fn func(ctx context.Context, w IndexWriter) error) error {
	return s.pool.DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		return fn(ctx, &indexWriter{db: tx})
	})
}

func (s *indexStore) StoredBlockHashes(ctx context.Context, below uint64, limit int) ([]BlockHash, error) {
	var rows []BlockHash
	err := s.pool.DB(ctx, false).Raw(`SELECT block, block_hash AS hash FROM (
			SELECT block, block_hash FROM pool_events WHERE block < ? AND deleted_at IS NULL
			UNION SELECT block, block_hash FROM nav_snapshots WHERE block < ? AND deleted_at IS NULL
			UNION SELECT block, block_hash FROM fills WHERE block < ? AND deleted_at IS NULL
		) AS stored ORDER BY block DESC LIMIT ?`, below, below, below, limit).Scan(&rows).Error
	return rows, err
}

// indexWriter is IndexWriter over one gorm transaction.
type indexWriter struct {
	db *gorm.DB
}

func (w *indexWriter) UpsertPool(ctx context.Context, p *models.Pool) error {
	return upsertPool(ctx, w.db, p)
}

func (w *indexWriter) OrphanPool(_ context.Context, address string) error {
	return w.db.Table("pools").Where("address = ?", lowerAddr(address)).
		Updates(map[string]any{"orphaned": true, "room_verified": false, colModifiedAt: time.Now()}).Error
}

func (w *indexWriter) OrphanPoolsCreatedFrom(_ context.Context, block uint64) error {
	return w.db.Table("pools").Where("created_block >= ? AND orphaned = false", block).
		Updates(map[string]any{"orphaned": true, colModifiedAt: time.Now()}).Error
}

func (w *indexWriter) UpsertMembership(ctx context.Context, m *models.PoolMembership) error {
	return upsertMembership(ctx, w.db, m)
}

func (w *indexWriter) DeleteMembershipsFrom(_ context.Context, block uint64) error {
	return w.db.Unscoped().Where("last_block >= ?", block).Delete(&models.PoolMembership{}).Error
}

func (w *indexWriter) InsertEventIfNew(ctx context.Context, e *models.PoolEvent) (bool, error) {
	return insertEventIfNew(ctx, w.db, e)
}

func (w *indexWriter) DeleteEventsFrom(_ context.Context, block uint64) error {
	return deleteFromBlock(w.db, block, &models.PoolEvent{})
}

func (w *indexWriter) InsertNavIfNew(ctx context.Context, s *models.NavSnapshot) (bool, error) {
	return insertNavIfNew(ctx, w.db, s)
}

func (w *indexWriter) DeleteNavsFrom(_ context.Context, block uint64) error {
	return deleteFromBlock(w.db, block, &models.NavSnapshot{})
}

func (w *indexWriter) InsertFillIfNew(ctx context.Context, f *models.Fill) (bool, error) {
	return insertFillIfNew(ctx, w.db, f)
}

func (w *indexWriter) DeleteFillsFrom(_ context.Context, block uint64) error {
	return deleteFromBlock(w.db, block, &models.Fill{})
}

func (w *indexWriter) SetCursor(ctx context.Context, name string, block uint64, hash string) error {
	return setCursor(ctx, w.db, name, block, hash)
}

func (w *indexWriter) PoolsTouchedFrom(_ context.Context, block uint64) ([]string, error) {
	var pools []string
	err := w.db.Model(&models.PoolEvent{}).Distinct("pool_address").
		Where("block >= ?", block).Pluck("pool_address", &pools).Error
	return pools, err
}

func (w *indexWriter) MembershipsTouchedFrom(_ context.Context, block uint64) ([]*models.PoolMembership, error) {
	var rows []*models.PoolMembership
	err := w.db.Where("last_block >= ?", block).Find(&rows).Error
	return rows, err
}

// Shared write helpers, used by the repositories and the index writer alike.

func upsertPool(ctx context.Context, db *gorm.DB, p *models.Pool) error {
	p.Address = lowerAddr(p.Address)
	p.Leader = lowerAddr(p.Leader)
	p.GenID(ctx)
	// room_verified is bound to what was verified: it survives a re-index
	// only while the pool keeps the room and leader it was verified with.
	// Only CreatePool (then SetRoomVerified) ever sets it true.
	assignments := clause.AssignmentColumns([]string{
		"market_id", "leader", "room_ref", "created_block", "created_log_index", "orphaned",
		"performance_fee_bps", "min_leader_skin_bps", "max_tvl_quote", "paused", colModifiedAt,
	})
	assignments = append(assignments, clause.Assignment{
		Column: clause.Column{Name: "room_verified"},
		Value: clause.Expr{SQL: "CASE WHEN pools.room_ref = EXCLUDED.room_ref AND pools.leader = EXCLUDED.leader " +
			"THEN pools.room_verified ELSE false END"},
	})
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "address"}},
		DoUpdates: assignments,
	}).Create(p).Error
}

func upsertMembership(ctx context.Context, db *gorm.DB, m *models.PoolMembership) error {
	m.PoolAddress = lowerAddr(m.PoolAddress)
	m.Wallet = lowerAddr(m.Wallet)
	m.GenID(ctx)
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "pool_address"}, {Name: "wallet"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"shares", "queued_shares", "cost_basis_quote", "last_block", colModifiedAt,
		}),
	}).Create(m).Error
}

func insertEventIfNew(ctx context.Context, db *gorm.DB, e *models.PoolEvent) (bool, error) {
	e.PoolAddress = lowerAddr(e.PoolAddress)
	e.GenID(ctx)
	res := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_key"}},
		DoNothing: true,
	}).Create(e)
	return res.RowsAffected == 1, res.Error
}

func insertNavIfNew(ctx context.Context, db *gorm.DB, s *models.NavSnapshot) (bool, error) {
	s.PoolAddress = lowerAddr(s.PoolAddress)
	s.GenID(ctx)
	res := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "pool_address"}, {Name: "block"}},
		DoNothing: true,
	}).Create(s)
	return res.RowsAffected == 1, res.Error
}

func insertFillIfNew(ctx context.Context, db *gorm.DB, f *models.Fill) (bool, error) {
	f.Maker, f.Taker, f.MarketID = lowerAddr(f.Maker), lowerAddr(f.Taker), lowerAddr(f.MarketID)
	f.GenID(ctx)
	res := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "event_key"}},
		DoNothing: true,
	}).Create(f)
	return res.RowsAffected == 1, res.Error
}

// deleteFromBlock hard-deletes rows at or after block: they are re-indexed
// under the same keys.
func deleteFromBlock(db *gorm.DB, block uint64, model any) error {
	return db.Unscoped().Where("block >= ?", block).Delete(model).Error
}

func setCursor(ctx context.Context, db *gorm.DB, name string, block uint64, hash string) error {
	row := &models.IndexCursor{Name: name, Block: block, BlockHash: hash}
	row.GenID(ctx)
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "name"}},
		DoUpdates: clause.AssignmentColumns([]string{colBlock, "block_hash", colModifiedAt}),
	}).Create(row).Error
}
