package business

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/metrics"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

const (
	// PoolIndexedEventName is the in-process event emitted for every pool
	// event the indexer writes; the card poster consumes it.
	PoolIndexedEventName = "pool.event.indexed"

	// IndexCursorName is the cursor row the indexer keeps.
	IndexCursorName = "chain"

	// maxLogSpan bounds one eth_getLogs range and one write transaction.
	maxLogSpan = uint64(2000)

	// defaultPollInterval is used when Run is given no interval.
	defaultPollInterval = 3 * time.Second
)

// ErrChainMoved is returned when the chain reorganised while a batch was
// being read; nothing from the batch is written and the next poll retries.
var ErrChainMoved = errors.New("chain moved while scanning; batch discarded")

// ErrReorgTooDeep is returned when no stored block within maxRewindFactor *
// ReorgDepth of the cursor matches the chain any more: the index cannot be
// repaired automatically and an operator must reset the cursor.
var ErrReorgTooDeep = errors.New("reorg deeper than the rewind bound; cursor reset required")

const (
	// maxRewindFactor bounds how far below the cursor a rewind may walk.
	maxRewindFactor = 10
	// announceFactor bounds, in reorg depths behind the head, how old an
	// event may be and still be announced as news (cards); older events are
	// a backfill and are indexed silently.
	announceFactor = 3
)

// Emitter emits in-process events; frame's events.Manager satisfies it.
type Emitter interface {
	Emit(ctx context.Context, name string, payload any) error
}

// IndexerRepos are the repositories the indexer reads and the store it
// writes through.
type IndexerRepos struct {
	Store       repository.IndexStore
	Pools       repository.PoolRepository
	Memberships repository.PoolMembershipRepository
	Events      repository.PoolEventRepository
	Navs        repository.NavSnapshotRepository
	Fills       repository.FillRepository
	Cursors     repository.IndexCursorRepository
}

// IndexerConfig is the chain the indexer follows.
type IndexerConfig struct {
	ChainID int64
	// Factory is the PoolFactory whose PoolCreated logs discover pools.
	Factory common.Address
	// Books are the order books whose OrderMatched logs become fills.
	Books map[string]common.Address
	// ReorgDepth is how far a rewind goes and what finalized means.
	ReorgDepth uint64
	// StartBlock is where a fresh deployment begins scanning.
	StartBlock uint64
}

// Indexer polls the chain for PoolCreated, pool events and OrderMatched logs
// and folds them into Postgres. Each range of blocks is read first (logs,
// then the pool views the derived rows need), checked against the headers
// it was read from, and only then written in one transaction together with
// the cursor; a reorg at the cursor rewinds events, snapshots, fills, pools
// and memberships and recomputes what survives from the pre-reorg state.
type Indexer struct {
	src     chain.Backend
	pools   *chain.PoolReader
	cfg     IndexerConfig
	repos   IndexerRepos
	emitter Emitter
	metrics *metrics.Metrics
}

// SetMetrics enables the indexer gauges (head lag, poll age, pool NAV).
func (ix *Indexer) SetMetrics(m *metrics.Metrics) { ix.metrics = m }

// NewIndexer creates the indexer. emitter may be nil (nothing is emitted).
func NewIndexer(src chain.Backend, cfg IndexerConfig, repos IndexerRepos, emitter Emitter) *Indexer {
	if cfg.ReorgDepth == 0 {
		cfg.ReorgDepth = 10
	}
	return &Indexer{src: src, pools: chain.NewPoolReader(src), cfg: cfg, repos: repos, emitter: emitter}
}

// ReorgDepth returns the configured reorg depth.
func (ix *Indexer) ReorgDepth() uint64 { return ix.cfg.ReorgDepth }

// Run polls every interval until ctx ends; for frame.WithBackgroundConsumer.
func (ix *Indexer) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = defaultPollInterval
	}
	if err := ix.Poll(ctx); err != nil {
		util.Log(ctx).WithError(err).Warn("indexer -- bootstrap poll failed")
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := ix.Poll(ctx); err != nil {
				util.Log(ctx).WithError(err).Warn("indexer -- poll failed")
			}
		}
	}
}

// Poll indexes everything between the cursor and the head read at its start,
// rewinding first when the block at the cursor has changed.
func (ix *Indexer) Poll(ctx context.Context) error {
	headHdr, err := ix.header(ctx, nil)
	if err != nil {
		return err
	}
	head, headHash := headHdr.Number.Uint64(), headHdr.Hash()

	cursor, cursorHash, err := ix.repos.Cursors.Get(ctx, IndexCursorName)
	if err != nil {
		return fmt.Errorf("read cursor: %w", err)
	}
	from := ix.cfg.StartBlock
	if cursorHash != "" {
		from, err = ix.checkReorg(ctx, cursor, cursorHash)
		if err != nil {
			return err
		}
	} else if cursor > 0 {
		from = cursor + 1
	}
	if from > head {
		ix.metrics.RecordHeadLag(ctx, 0)
		ix.metrics.MarkPolled()
		return nil
	}
	for start := from; start <= head; start += maxLogSpan {
		end := min(start+maxLogSpan-1, head)
		if err = ix.indexRange(ctx, start, end, head, headHash); err != nil {
			return err
		}
		ix.metrics.RecordHeadLag(ctx, head-end)
	}
	ix.metrics.MarkPolled()
	return nil
}

// checkReorg compares the stored hash at the cursor with the chain. On a
// mismatch, or when the chain no longer has a block at the cursor, it walks
// back through the blocks rows were stored from until one still matches the
// chain and rewinds to the block after it; with no stored evidence it rewinds
// a full reorg depth. A mismatch older than maxRewindFactor reorg depths is
// refused (ErrReorgTooDeep).
func (ix *Indexer) checkReorg(ctx context.Context, cursor uint64, cursorHash string) (uint64, error) {
	hdr, err := ix.header(ctx, new(big.Int).SetUint64(cursor))
	switch {
	case errors.Is(err, ErrBlockMissing):
		// The chain is shorter than the cursor (node reset, or a database
		// that outlived its chain): the block at the cursor is gone, which
		// is the same situation as a changed hash.
	case err != nil:
		return 0, err
	case hdr.Hash().Hex() == cursorHash:
		return cursor + 1, nil
	}
	rewindTo, err := ix.findRewindHeight(ctx, cursor)
	if err != nil {
		return 0, err
	}
	util.Log(ctx).WithFields(map[string]any{"cursor": cursor, "rewind_to": rewindTo}).
		Warn("indexer -- block at cursor changed; rewinding")
	if err = ix.rewind(ctx, rewindTo); err != nil {
		return 0, err
	}
	return rewindTo, nil
}

// findRewindHeight returns the first block to rescan after a reorg at cursor.
func (ix *Indexer) findRewindHeight(ctx context.Context, cursor uint64) (uint64, error) {
	bound := uint64(0)
	if span := maxRewindFactor * ix.cfg.ReorgDepth; cursor > span {
		bound = cursor - span
	}
	stored, err := ix.repos.Store.StoredBlockHashes(ctx, cursor, int(maxRewindFactor*ix.cfg.ReorgDepth)+1)
	if err != nil {
		return 0, fmt.Errorf("stored block hashes: %w", err)
	}
	for _, sb := range stored {
		if sb.Block < bound {
			return 0, fmt.Errorf("%w: cursor %d, oldest unmatched %d", ErrReorgTooDeep, cursor, sb.Block)
		}
		hdr, herr := ix.header(ctx, new(big.Int).SetUint64(sb.Block))
		if errors.Is(herr, ErrBlockMissing) {
			continue // above the new head: cannot match
		}
		if herr != nil {
			return 0, herr
		}
		if hdr.Hash().Hex() == sb.Hash {
			return sb.Block + 1, nil
		}
	}
	// Nothing stored below the cursor still matches, or nothing is stored
	// there at all: the whole window is rescanned.
	rewindTo := uint64(0)
	if cursor > ix.cfg.ReorgDepth {
		rewindTo = cursor - ix.cfg.ReorgDepth
	}
	if len(stored) > 0 && rewindTo > stored[len(stored)-1].Block {
		rewindTo = stored[len(stored)-1].Block
	}
	return rewindTo, nil
}

// rewind drops every row derived from blocks at or after rewindTo and, for
// the pools that survive, rewrites their governance fields and the touched
// wallets' shares as they were just before rewindTo. The touched sets are
// read on the transaction's own (primary) handle, the chain is read before
// any write, and the deletes, rewrites and the cursor (rewindTo-1, or cleared
// when rewinding to genesis) commit together, so a crash in between can never
// leave a cursor that claims deleted data.
func (ix *Indexer) rewind(ctx context.Context, rewindTo uint64) error {
	var (
		cursorBlock uint64
		cursorHash  string
	)
	if rewindTo > 0 {
		hdr, err := ix.header(ctx, new(big.Int).SetUint64(rewindTo-1))
		if err != nil {
			return err
		}
		cursorBlock, cursorHash = rewindTo-1, hdr.Hash().Hex()
	}
	return ix.repos.Store.Transaction(ctx, func(ctx context.Context, w repository.IndexWriter) error {
		poolRewrites, memberRewrites, err := ix.rewindState(ctx, w, rewindTo)
		if err != nil {
			return err
		}
		for name, del := range map[string]func(context.Context, uint64) error{
			"pool_events": w.DeleteEventsFrom, "nav_snapshots": w.DeleteNavsFrom, "fills": w.DeleteFillsFrom,
			"pools": w.OrphanPoolsCreatedFrom, "pool_memberships": w.DeleteMembershipsFrom,
		} {
			if err = del(ctx, rewindTo); err != nil {
				return fmt.Errorf("rewind %s from %d: %w", name, rewindTo, err)
			}
		}
		for _, p := range poolRewrites {
			if err = w.UpsertPool(ctx, p); err != nil {
				return fmt.Errorf("rewind pool %s: %w", p.Address, err)
			}
		}
		for _, m := range memberRewrites {
			if err = w.UpsertMembership(ctx, m); err != nil {
				return fmt.Errorf("rewind membership %s/%s: %w", m.PoolAddress, m.Wallet, err)
			}
		}
		if err = w.SetCursor(ctx, IndexCursorName, cursorBlock, cursorHash); err != nil {
			return fmt.Errorf("rewind cursor: %w", err)
		}
		return nil
	})
}

// rewindState reads, on the transaction handle, what the rewind is about to
// delete and computes from chain state at rewindTo-1 the rows that survive.
func (ix *Indexer) rewindState(
	ctx context.Context, w repository.IndexWriter, rewindTo uint64,
) ([]*models.Pool, []*models.PoolMembership, error) {
	touchedPools, err := w.PoolsTouchedFrom(ctx, rewindTo)
	if err != nil {
		return nil, nil, fmt.Errorf("rewind: pools touched: %w", err)
	}
	touchedMembers, err := w.MembershipsTouchedFrom(ctx, rewindTo)
	if err != nil {
		return nil, nil, fmt.Errorf("rewind: memberships touched: %w", err)
	}
	if rewindTo == 0 {
		return nil, nil, nil // everything derived is deleted and re-indexed from genesis
	}
	for _, m := range touchedMembers {
		touchedPools = append(touchedPools, m.PoolAddress)
	}
	at := new(big.Int).SetUint64(rewindTo - 1)
	survivors := map[string]*models.Pool{}
	var poolRewrites []*models.Pool
	for _, addr := range touchedPools {
		if _, seen := survivors[addr]; seen {
			continue
		}
		pool, perr := ix.repos.Pools.GetByAddress(ctx, addr)
		if perr != nil {
			if data.ErrorIsNoRows(perr) {
				continue
			}
			return nil, nil, fmt.Errorf("rewind: load pool %s: %w", addr, perr)
		}
		if pool.CreatedBlock >= rewindTo {
			continue // orphaned below; re-indexed from PoolCreated if the chain still has it
		}
		snap, serr := ix.pools.Snapshot(ctx, common.HexToAddress(addr), at)
		if serr != nil {
			return nil, nil, fmt.Errorf("%w: rewind snapshot %s: %w", ErrChainUnavailable, addr, serr)
		}
		applySnapshot(pool, &snap)
		survivors[addr] = pool
		poolRewrites = append(poolRewrites, pool)
	}
	var memberRewrites []*models.PoolMembership
	for _, m := range touchedMembers {
		if _, ok := survivors[m.PoolAddress]; !ok {
			continue
		}
		shares, queued, serr := ix.pools.Shares(ctx, common.HexToAddress(m.PoolAddress),
			common.HexToAddress(m.Wallet), at)
		if serr != nil {
			return nil, nil, fmt.Errorf("%w: rewind shares %s/%s: %w", ErrChainUnavailable, m.PoolAddress, m.Wallet, serr)
		}
		memberRewrites = append(memberRewrites, &models.PoolMembership{
			PoolAddress: m.PoolAddress, Wallet: m.Wallet, CostBasisQuote: m.CostBasisQuote,
			Shares: shares.String(), QueuedShares: queued.String(), LastBlock: rewindTo - 1,
		})
	}
	return poolRewrites, memberRewrites, nil
}

// batch is everything one block range produces, read from chain before any
// of it is written.
type batch struct {
	start, end uint64
	// blockHashes are the hashes the logs were read from, by block.
	blockHashes map[uint64]common.Hash
	pools       []*models.Pool
	// orphan are live pools that lose their room to a pool in this batch.
	orphan []string
	events []eventWrite
	fills  []*models.Fill
}

// eventWrite is one pool event with the rows derived from it.
type eventWrite struct {
	event       *models.PoolEvent
	memberships []*models.PoolMembership
	nav         *models.NavSnapshot
	poolRefresh *models.Pool
}

// indexRange reads [start, end], verifies it against the chain and writes it
// in one transaction with the cursor at end.
func (ix *Indexer) indexRange(ctx context.Context, start, end, head uint64, headHash common.Hash) error {
	b, err := ix.gather(ctx, start, end)
	if err != nil {
		return err
	}
	endHdr, err := ix.verify(ctx, b, end, head, headHash)
	if err != nil {
		return err
	}
	var emitted []*models.PoolEvent
	err = ix.repos.Store.Transaction(ctx, func(ctx context.Context, w repository.IndexWriter) error {
		emitted = emitted[:0]
		for _, addr := range b.orphan {
			if werr := w.OrphanPool(ctx, addr); werr != nil {
				return fmt.Errorf("orphan pool %s: %w", addr, werr)
			}
		}
		for _, p := range b.pools {
			if werr := w.UpsertPool(ctx, p); werr != nil {
				return fmt.Errorf("upsert pool %s: %w", p.Address, werr)
			}
		}
		for _, ew := range b.events {
			isNew, werr := w.InsertEventIfNew(ctx, ew.event)
			if werr != nil {
				return fmt.Errorf("insert pool event %s: %w", ew.event.EventKey, werr)
			}
			// Derived rows are idempotent, so they are refreshed even when
			// the event itself was already there; only the emit is skipped.
			for _, m := range ew.memberships {
				if werr = w.UpsertMembership(ctx, m); werr != nil {
					return fmt.Errorf("upsert membership: %w", werr)
				}
			}
			if ew.nav != nil {
				if _, werr = w.InsertNavIfNew(ctx, ew.nav); werr != nil {
					return fmt.Errorf("insert nav snapshot %s@%d: %w", ew.nav.PoolAddress, ew.nav.Block, werr)
				}
			}
			if ew.poolRefresh != nil {
				if werr = w.UpsertPool(ctx, ew.poolRefresh); werr != nil {
					return fmt.Errorf("refresh pool %s: %w", ew.poolRefresh.Address, werr)
				}
			}
			if isNew {
				emitted = append(emitted, ew.event)
			}
		}
		for _, f := range b.fills {
			if _, werr := w.InsertFillIfNew(ctx, f); werr != nil {
				return fmt.Errorf("insert fill %s: %w", f.EventKey, werr)
			}
		}
		return w.SetCursor(ctx, IndexCursorName, end, endHdr.Hash().Hex())
	})
	if err != nil {
		return err
	}
	for _, e := range emitted {
		if ix.isNews(e.Block, head) {
			ix.emit(ctx, e)
		}
	}
	for _, ew := range b.events {
		if ew.nav != nil {
			ix.metrics.RecordPool(ctx, common.HexToAddress(ew.nav.PoolAddress).Hex(),
				bigFloat(ew.nav.NavPerShare), bigFloat(ew.nav.QueuedShares))
		}
	}
	return nil
}

// bigFloat converts a decimal string to float64 for a gauge; 0 when unparsable.
func bigFloat(v string) float64 {
	f, ok := new(big.Float).SetString(v)
	if !ok {
		return 0
	}
	out, _ := f.Float64()
	return out
}

// isNews reports whether an event at block is recent enough to announce:
// within announceFactor reorg depths of the head. Older events are a
// backfill, indexed silently so a fresh deployment does not post a card per
// historical event.
func (ix *Indexer) isNews(block, head uint64) bool {
	return block+announceFactor*ix.cfg.ReorgDepth >= head
}

// verify checks that the blocks the batch was read from are still the chain's
// (their headers hash as the logs said) and that the head read at the start
// of the poll has not been replaced.
func (ix *Indexer) verify(ctx context.Context, b *batch, end, head uint64, headHash common.Hash) (*types.Header, error) {
	for block, hash := range b.blockHashes {
		hdr, err := ix.header(ctx, new(big.Int).SetUint64(block))
		if err != nil {
			return nil, err
		}
		if hdr.Hash() != hash {
			return nil, fmt.Errorf("%w: block %d", ErrChainMoved, block)
		}
	}
	headAgain, err := ix.header(ctx, new(big.Int).SetUint64(head))
	if err != nil {
		return nil, err
	}
	if headAgain.Hash() != headHash {
		return nil, fmt.Errorf("%w: head %d", ErrChainMoved, head)
	}
	if end == head {
		return headAgain, nil
	}
	return ix.header(ctx, new(big.Int).SetUint64(end))
}

// gather reads the range: new pools first (so their events in the same
// range are seen), then pool events with the views their derived rows need,
// then fills.
func (ix *Indexer) gather(ctx context.Context, start, end uint64) (*batch, error) {
	b := &batch{start: start, end: end, blockHashes: map[uint64]common.Hash{}}
	known, err := ix.knownPools(ctx)
	if err != nil {
		return nil, err
	}
	created := map[common.Address]*models.Pool{}
	if ix.cfg.Factory != (common.Address{}) {
		logs, ferr := ix.filter(ctx, start, end, []common.Address{ix.cfg.Factory}, []common.Hash{chain.PoolCreatedTopic()})
		if ferr != nil {
			return nil, ferr
		}
		for _, lg := range logs {
			b.blockHashes[lg.BlockNumber] = lg.BlockHash
			pool, ew, cerr := ix.gatherPoolCreated(ctx, lg)
			if cerr != nil {
				return nil, cerr
			}
			if loser := ix.resolveRoomCollision(ctx, pool, created); loser != "" {
				b.orphan = append(b.orphan, loser)
			}
			b.pools = append(b.pools, pool)
			b.events = append(b.events, ew)
			created[common.HexToAddress(pool.Address)] = pool
			known[common.HexToAddress(pool.Address)] = true
		}
	}
	if len(known) > 0 {
		logs, ferr := ix.filter(ctx, start, end, sortedAddrs(known), chain.PoolEventTopics())
		if ferr != nil {
			return nil, ferr
		}
		for _, lg := range logs {
			ew, ok, gerr := ix.gatherPoolEvent(ctx, lg, created)
			if gerr != nil {
				return nil, gerr
			}
			if !ok {
				continue
			}
			b.blockHashes[lg.BlockNumber] = lg.BlockHash
			b.events = append(b.events, ew)
		}
	}
	if len(ix.cfg.Books) > 0 {
		books := make([]common.Address, 0, len(ix.cfg.Books))
		for _, bk := range ix.cfg.Books {
			books = append(books, bk)
		}
		logs, ferr := ix.filter(ctx, start, end, books, []common.Hash{chain.OrderMatchedTopic()})
		if ferr != nil {
			return nil, ferr
		}
		for _, lg := range logs {
			fill, derr := chain.DecodeOrderMatched(ix.cfg.ChainID, lg)
			if derr != nil {
				util.Log(ctx).WithError(derr).WithField("block", lg.BlockNumber).Debug("indexer -- skipping fill log")
				continue
			}
			b.blockHashes[lg.BlockNumber] = lg.BlockHash
			b.fills = append(b.fills, &models.Fill{
				EventKey: fill.EventKey, MarketID: fill.MarketID, FillID: fill.FillID,
				Maker: fill.Maker, Taker: fill.Taker, TakerIsBuy: fill.TakerIsBuy,
				Price: fill.Price, BaseAmount: fill.BaseAmount, QuoteAmount: fill.QuoteAmount,
				TakerFee: fill.TakerFee, MakerFee: fill.MakerFee,
				Block: fill.Block, BlockHash: fill.BlockHash, TxHash: fill.TxHash,
			})
		}
	}
	return b, nil
}

// resolveRoomCollision keeps one live pool per room. When pool's room is
// held by another live pool (in the database or earlier in this batch): a
// verified holder is never displaced (the newcomer stays orphaned); a
// verified newcomer displaces an unverified holder; with neither verified
// the newer creation (block, then log index) stays live. The loser is
// orphaned with its trust dropped. It returns the address to orphan, or ""
// when pool itself loses (it is then written orphaned).
func (ix *Indexer) resolveRoomCollision(ctx context.Context, pool *models.Pool, created map[common.Address]*models.Pool) string {
	if pool.RoomRef == "" {
		return ""
	}
	var holder *models.Pool
	for _, c := range created {
		if c.RoomRef == pool.RoomRef && !c.Orphaned && !strings.EqualFold(c.Address, pool.Address) {
			holder = c
		}
	}
	if holder == nil {
		existing, err := ix.repos.Pools.GetByRoomRef(ctx, pool.RoomRef)
		if err != nil || strings.EqualFold(existing.Address, pool.Address) {
			return ""
		}
		holder = existing
	}
	poolIsNewer := pool.CreatedBlock > holder.CreatedBlock ||
		(pool.CreatedBlock == holder.CreatedBlock && pool.CreatedLogIndex > holder.CreatedLogIndex)
	log := util.Log(ctx).WithFields(map[string]any{"room_ref": pool.RoomRef, "pool": pool.Address,
		"holder": holder.Address, "holder_verified": holder.RoomVerified, "pool_verified": pool.RoomVerified})
	var poolWins bool
	switch {
	case holder.RoomVerified && !pool.RoomVerified:
		poolWins = false // a binding the service verified is never displaced by chain state alone
	case pool.RoomVerified && !holder.RoomVerified:
		poolWins = true
	case holder.RoomVerified && pool.RoomVerified:
		poolWins = false // cannot both be verified; keep the one already serving the room
	default:
		poolWins = poolIsNewer
	}
	if poolWins {
		log.Warn("indexer -- room already held by a live pool; the holder is orphaned")
		holder.Orphaned, holder.RoomVerified = true, false
		return holder.Address
	}
	log.Warn("indexer -- room already held by a live pool that keeps it; this pool stays orphaned")
	pool.Orphaned, pool.RoomVerified = true, false
	return ""
}

// gatherPoolCreated decodes a PoolCreated log and snapshots the new pool.
func (ix *Indexer) gatherPoolCreated(ctx context.Context, lg types.Log) (*models.Pool, eventWrite, error) {
	created, err := chain.DecodePoolCreated(lg)
	if err != nil {
		return nil, eventWrite{}, fmt.Errorf("pool created at %d: %w", lg.BlockNumber, err)
	}
	snap, err := ix.pools.Snapshot(ctx, created.Pool, new(big.Int).SetUint64(created.Block))
	if err != nil {
		return nil, eventWrite{}, fmt.Errorf("%w: snapshot %s: %w", ErrChainUnavailable, created.Pool.Hex(), err)
	}
	pool := &models.Pool{
		Address:         created.Pool.Hex(),
		MarketID:        created.MarketID.Hex(),
		Leader:          created.Leader.Hex(),
		RoomRef:         created.RoomRef,
		CreatedBlock:    created.Block,
		CreatedLogIndex: created.LogIndex,
	}
	applySnapshot(pool, &snap)
	// A pool already known (possibly orphaned by the rewind that led here)
	// carries its verified binding into the re-index while room and leader
	// are unchanged, so collision resolution sees the trust the service gave
	// it and a verified pool is never displaced on chain ordering alone.
	if existing, gerr := ix.repos.Pools.GetByAddressAny(ctx, pool.Address); gerr == nil {
		if existing.RoomRef == pool.RoomRef && strings.EqualFold(existing.Leader, pool.Leader) {
			pool.RoomVerified = existing.RoomVerified
		}
	} else if !data.ErrorIsNoRows(gerr) {
		return nil, eventWrite{}, fmt.Errorf("load pool %s: %w", pool.Address, gerr)
	}
	ew := eventWrite{
		event: &models.PoolEvent{
			EventKey:    chain.EventKey(ix.cfg.ChainID, lg),
			PoolAddress: created.Pool.Hex(),
			Kind:        models.PoolEventCreated,
			Block:       created.Block,
			BlockHash:   created.BlockHash,
			TxHash:      created.TxHash,
			LogIndex:    created.LogIndex,
			Payload: data.JSONMap{"marketId": created.MarketID.Hex(), "leader": created.Leader.Hex(),
				"roomRef": created.RoomRef},
			At: time.Now().UTC(),
		},
		nav: navSnapshot(created.Pool, created.Block, created.BlockHash, &snap),
	}
	return pool, ew, nil
}

// gatherPoolEvent decodes a pool log and reads the views its derived rows
// need: the touched wallets' shares and the pool's NAV at that block.
func (ix *Indexer) gatherPoolEvent(
	ctx context.Context, lg types.Log, created map[common.Address]*models.Pool,
) (eventWrite, bool, error) {
	decoded, err := chain.DecodePoolEvent(ix.cfg.ChainID, lg)
	if err != nil {
		util.Log(ctx).WithError(err).WithField("block", lg.BlockNumber).Debug("indexer -- skipping log")
		return eventWrite{}, false, nil
	}
	block := new(big.Int).SetUint64(decoded.Block)
	ew := eventWrite{event: &models.PoolEvent{
		EventKey:    decoded.EventKey,
		PoolAddress: decoded.Pool.Hex(),
		Kind:        decoded.Kind,
		Block:       decoded.Block,
		BlockHash:   decoded.BlockHash,
		TxHash:      decoded.TxHash,
		LogIndex:    decoded.LogIndex,
		Payload:     data.JSONMap(decoded.Payload),
		At:          time.Now().UTC(),
	}}
	for _, wallet := range decoded.Wallets {
		m, merr := ix.membershipAt(ctx, decoded.Pool, common.HexToAddress(wallet), block)
		if merr != nil {
			return eventWrite{}, false, merr
		}
		ew.memberships = append(ew.memberships, m)
	}
	snap, err := ix.pools.Snapshot(ctx, decoded.Pool, block)
	if err != nil {
		return eventWrite{}, false, fmt.Errorf("%w: snapshot %s@%d: %w", ErrChainUnavailable, decoded.Pool.Hex(), decoded.Block, err)
	}
	ew.nav = navSnapshot(decoded.Pool, decoded.Block, decoded.BlockHash, &snap)
	switch decoded.Kind {
	case models.PoolEventPaused, models.PoolEventLeaderReplaced, models.PoolEventMaxTvlSet, models.PoolEventFeeSet:
		pool, ok := created[decoded.Pool]
		if !ok {
			pool, err = ix.repos.Pools.GetByAddress(ctx, decoded.Pool.Hex())
			if err != nil {
				return eventWrite{}, false, fmt.Errorf("load pool %s: %w", decoded.Pool.Hex(), err)
			}
		}
		refreshed := *pool
		applySnapshot(&refreshed, &snap)
		ew.poolRefresh = &refreshed
	}
	return ew, true, nil
}

// membershipAt reads a wallet's shares at block, keeping its cost basis.
func (ix *Indexer) membershipAt(
	ctx context.Context, pool, wallet common.Address, block *big.Int,
) (*models.PoolMembership, error) {
	shares, queued, err := ix.pools.Shares(ctx, pool, wallet, block)
	if err != nil {
		return nil, fmt.Errorf("%w: shares %s/%s: %w", ErrChainUnavailable, pool.Hex(), wallet.Hex(), err)
	}
	m := &models.PoolMembership{PoolAddress: pool.Hex(), Wallet: wallet.Hex(), CostBasisQuote: "0",
		Shares: shares.String(), QueuedShares: queued.String(), LastBlock: block.Uint64()}
	existing, err := ix.repos.Memberships.Get(ctx, pool.Hex(), wallet.Hex())
	if err != nil && !data.ErrorIsNoRows(err) {
		return nil, fmt.Errorf("load membership: %w", err)
	}
	if existing != nil {
		m.CostBasisQuote = existing.CostBasisQuote
	}
	return m, nil
}

func applySnapshot(pool *models.Pool, snap *chain.PoolSnapshot) {
	pool.Leader = snap.Leader.Hex()
	pool.Paused = snap.Paused
	pool.PerformanceFeeBps = snap.PerformanceFeeBps
	pool.MinLeaderSkinBps = snap.MinLeaderSkinBps
	pool.MaxTvlQuote = snap.MaxTvlQuote.String()
}

func navSnapshot(pool common.Address, block uint64, blockHash string, snap *chain.PoolSnapshot) *models.NavSnapshot {
	return &models.NavSnapshot{
		PoolAddress:  pool.Hex(),
		Block:        block,
		BlockHash:    blockHash,
		NavPerShare:  snap.NavPerShare.String(),
		Nav:          snap.Nav.String(),
		TotalShares:  snap.TotalShares.String(),
		QueuedShares: bigString(snap.QueuedRedeemShares),
		Mark:         bigString(snap.Mark),
		At:           time.Now().UTC(),
	}
}

func bigString(v *big.Int) string {
	if v == nil {
		return "0"
	}
	return v.String()
}

func (ix *Indexer) header(ctx context.Context, number *big.Int) (*types.Header, error) {
	hdr, err := ix.src.HeaderByNumber(ctx, number)
	if errors.Is(err, ethereum.NotFound) || (err == nil && (hdr == nil || hdr.Number == nil)) {
		return nil, fmt.Errorf("%w: header %v", ErrBlockMissing, number)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: header: %w", ErrChainUnavailable, err)
	}
	return hdr, nil
}

func (ix *Indexer) filter(
	ctx context.Context, start, end uint64, addrs []common.Address, topics []common.Hash,
) ([]types.Log, error) {
	logs, err := ix.src.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(start),
		ToBlock:   new(big.Int).SetUint64(end),
		Addresses: addrs,
		Topics:    [][]common.Hash{topics},
	})
	if err != nil {
		return nil, fmt.Errorf("%w: logs %d-%d: %w", ErrChainUnavailable, start, end, err)
	}
	sort.SliceStable(logs, func(i, j int) bool {
		if logs[i].BlockNumber != logs[j].BlockNumber {
			return logs[i].BlockNumber < logs[j].BlockNumber
		}
		return logs[i].Index < logs[j].Index
	})
	return logs, nil
}

func (ix *Indexer) knownPools(ctx context.Context) (map[common.Address]bool, error) {
	list, err := ix.repos.Pools.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pools: %w", err)
	}
	known := make(map[common.Address]bool, len(list))
	for _, p := range list {
		known[common.HexToAddress(p.Address)] = true
	}
	return known, nil
}

func sortedAddrs(set map[common.Address]bool) []common.Address {
	out := make([]common.Address, 0, len(set))
	for a := range set {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Cmp(out[j]) < 0 })
	return out
}

func (ix *Indexer) emit(ctx context.Context, e *models.PoolEvent) {
	if ix.emitter == nil {
		return
	}
	err := ix.emitter.Emit(ctx, PoolIndexedEventName, &socialtraderv1.PoolIndexed{
		Pool: common.HexToAddress(e.PoolAddress).Hex(), Kind: e.Kind, EventKey: e.EventKey, Block: e.Block,
	})
	if err != nil {
		util.Log(ctx).WithError(err).WithField("event_key", e.EventKey).Warn("indexer -- could not emit pool event")
	}
}
