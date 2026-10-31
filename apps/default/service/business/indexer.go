package business

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"time"

	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/util"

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

	// maxLogSpan bounds one eth_getLogs range.
	maxLogSpan = uint64(2000)

	// defaultPollInterval is used when Run is given no interval.
	defaultPollInterval = 3 * time.Second
)

// Emitter emits in-process events; frame's events.Manager satisfies it.
type Emitter interface {
	Emit(ctx context.Context, name string, payload any) error
}

// IndexerRepos are the repositories the indexer writes.
type IndexerRepos struct {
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
// and folds them into Postgres, rewinding on reorgs.
type Indexer struct {
	src     chain.Backend
	pools   *chain.PoolReader
	cfg     IndexerConfig
	repos   IndexerRepos
	emitter Emitter
}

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

// Poll indexes everything between the cursor and the head, rewinding first
// when the block at the cursor has changed.
func (ix *Indexer) Poll(ctx context.Context) error {
	head, err := ix.src.BlockNumber(ctx)
	if err != nil {
		return fmt.Errorf("%w: head: %w", ErrChainUnavailable, err)
	}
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
		return nil
	}
	for start := from; start <= head; start += maxLogSpan {
		end := min(start+maxLogSpan-1, head)
		if err = ix.indexRange(ctx, start, end); err != nil {
			return err
		}
	}
	hdr, err := ix.src.HeaderByNumber(ctx, new(big.Int).SetUint64(head))
	if err != nil {
		return fmt.Errorf("%w: header %d: %w", ErrChainUnavailable, head, err)
	}
	return ix.repos.Cursors.Set(ctx, IndexCursorName, head, hdr.Hash().Hex())
}

// checkReorg compares the stored hash at the cursor with the chain. On a
// mismatch it deletes everything indexed from reorgDepth blocks before the
// cursor and returns that height to rescan from; otherwise cursor+1.
func (ix *Indexer) checkReorg(ctx context.Context, cursor uint64, cursorHash string) (uint64, error) {
	hdr, err := ix.src.HeaderByNumber(ctx, new(big.Int).SetUint64(cursor))
	if err != nil {
		return 0, fmt.Errorf("%w: header %d: %w", ErrChainUnavailable, cursor, err)
	}
	if hdr.Hash().Hex() == cursorHash {
		return cursor + 1, nil
	}
	rewindTo := uint64(0)
	if cursor > ix.cfg.ReorgDepth {
		rewindTo = cursor - ix.cfg.ReorgDepth
	}
	util.Log(ctx).WithFields(map[string]any{"cursor": cursor, "rewind_to": rewindTo}).
		Warn("indexer -- block at cursor changed; rewinding")
	for name, del := range map[string]func(context.Context, uint64) error{
		"pool_events": ix.repos.Events.DeleteFromBlock, "nav_snapshots": ix.repos.Navs.DeleteFromBlock,
		"fills": ix.repos.Fills.DeleteFromBlock,
	} {
		if err = del(ctx, rewindTo); err != nil {
			return 0, fmt.Errorf("rewind %s from %d: %w", name, rewindTo, err)
		}
	}
	return rewindTo, nil
}

// indexRange indexes [start, end]: new pools first (so their events in the
// same range are seen), then pool events, then fills.
func (ix *Indexer) indexRange(ctx context.Context, start, end uint64) error {
	known, err := ix.knownPools(ctx)
	if err != nil {
		return err
	}
	if ix.cfg.Factory != (common.Address{}) {
		created, ferr := ix.filter(ctx, start, end, []common.Address{ix.cfg.Factory},
			[]common.Hash{chain.PoolCreatedTopic()})
		if ferr != nil {
			return ferr
		}
		for _, lg := range created {
			pool, cerr := ix.indexPoolCreated(ctx, lg)
			if cerr != nil {
				return cerr
			}
			known[pool] = true
		}
	}
	if len(known) > 0 {
		addrs := sortedAddrs(known)
		logs, ferr := ix.filter(ctx, start, end, addrs, chain.PoolEventTopics())
		if ferr != nil {
			return ferr
		}
		if err = ix.indexPoolEvents(ctx, logs); err != nil {
			return err
		}
	}
	if len(ix.cfg.Books) > 0 {
		books := make([]common.Address, 0, len(ix.cfg.Books))
		for _, b := range ix.cfg.Books {
			books = append(books, b)
		}
		logs, ferr := ix.filter(ctx, start, end, books, []common.Hash{chain.OrderMatchedTopic()})
		if ferr != nil {
			return ferr
		}
		for _, lg := range logs {
			if err = ix.indexFill(ctx, lg); err != nil {
				return err
			}
		}
	}
	return nil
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

// indexPoolCreated records a new pool from its PoolCreated log and snapshots it.
func (ix *Indexer) indexPoolCreated(ctx context.Context, lg types.Log) (common.Address, error) {
	created, err := chain.DecodePoolCreated(lg)
	if err != nil {
		return common.Address{}, fmt.Errorf("pool created at %d: %w", lg.BlockNumber, err)
	}
	snap, err := ix.pools.Snapshot(ctx, created.Pool, new(big.Int).SetUint64(created.Block))
	if err != nil {
		return common.Address{}, fmt.Errorf("%w: snapshot %s: %w", ErrChainUnavailable, created.Pool.Hex(), err)
	}
	pool := &models.Pool{
		Address:           created.Pool.Hex(),
		MarketID:          created.MarketID.Hex(),
		Leader:            created.Leader.Hex(),
		RoomRef:           created.RoomRef,
		PerformanceFeeBps: snap.PerformanceFeeBps,
		MinLeaderSkinBps:  snap.MinLeaderSkinBps,
		MaxTvlQuote:       snap.MaxTvlQuote.String(),
		Paused:            snap.Paused,
		CreatedBlock:      created.Block,
	}
	if err = ix.repos.Pools.Upsert(ctx, pool); err != nil {
		return common.Address{}, fmt.Errorf("upsert pool %s: %w", created.Pool.Hex(), err)
	}
	event := &models.PoolEvent{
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
	}
	isNew, err := ix.repos.Events.InsertIfNew(ctx, event)
	if err != nil {
		return common.Address{}, fmt.Errorf("insert pool created: %w", err)
	}
	if err = ix.writeSnapshot(ctx, created.Pool, created.Block, created.BlockHash, &snap); err != nil {
		return common.Address{}, err
	}
	if isNew {
		ix.emit(ctx, created.Pool, models.PoolEventCreated, event.EventKey, created.Block)
	}
	return created.Pool, nil
}

// indexPoolEvents folds decoded pool logs: the event row, the touched
// wallets' shares and one NAV snapshot per (pool, block).
func (ix *Indexer) indexPoolEvents(ctx context.Context, logs []types.Log) error {
	for _, lg := range logs {
		decoded, err := chain.DecodePoolEvent(ix.cfg.ChainID, lg)
		if err != nil {
			util.Log(ctx).WithError(err).WithField("block", lg.BlockNumber).Debug("indexer -- skipping log")
			continue
		}
		event := &models.PoolEvent{
			EventKey:    decoded.EventKey,
			PoolAddress: decoded.Pool.Hex(),
			Kind:        decoded.Kind,
			Block:       decoded.Block,
			BlockHash:   decoded.BlockHash,
			TxHash:      decoded.TxHash,
			LogIndex:    decoded.LogIndex,
			Payload:     data.JSONMap(decoded.Payload),
			At:          time.Now().UTC(),
		}
		isNew, err := ix.repos.Events.InsertIfNew(ctx, event)
		if err != nil {
			return fmt.Errorf("insert pool event %s: %w", decoded.EventKey, err)
		}
		if !isNew {
			continue
		}
		block := new(big.Int).SetUint64(decoded.Block)
		for _, wallet := range decoded.Wallets {
			if err = ix.refreshMembership(ctx, decoded.Pool, common.HexToAddress(wallet), block); err != nil {
				return err
			}
		}
		snap, err := ix.pools.Snapshot(ctx, decoded.Pool, block)
		if err != nil {
			return fmt.Errorf("%w: snapshot %s@%d: %w", ErrChainUnavailable, decoded.Pool.Hex(), decoded.Block, err)
		}
		if err = ix.writeSnapshot(ctx, decoded.Pool, decoded.Block, decoded.BlockHash, &snap); err != nil {
			return err
		}
		if err = ix.refreshPool(ctx, decoded, &snap); err != nil {
			return err
		}
		ix.emit(ctx, decoded.Pool, decoded.Kind, decoded.EventKey, decoded.Block)
	}
	return nil
}

// refreshPool updates the pool's governance fields after an event that changes them.
func (ix *Indexer) refreshPool(ctx context.Context, decoded chain.PoolEventDecoded, snap *chain.PoolSnapshot) error {
	switch decoded.Kind {
	case models.PoolEventPaused, models.PoolEventLeaderReplaced, models.PoolEventMaxTvlSet, models.PoolEventFeeSet:
	default:
		return nil
	}
	pool, err := ix.repos.Pools.GetByAddress(ctx, decoded.Pool.Hex())
	if err != nil {
		return fmt.Errorf("load pool %s: %w", decoded.Pool.Hex(), err)
	}
	pool.Leader = snap.Leader.Hex()
	pool.Paused = snap.Paused
	pool.PerformanceFeeBps = snap.PerformanceFeeBps
	pool.MinLeaderSkinBps = snap.MinLeaderSkinBps
	pool.MaxTvlQuote = snap.MaxTvlQuote.String()
	if err = ix.repos.Pools.Upsert(ctx, pool); err != nil {
		return fmt.Errorf("refresh pool %s: %w", decoded.Pool.Hex(), err)
	}
	return nil
}

func (ix *Indexer) refreshMembership(ctx context.Context, pool, wallet common.Address, block *big.Int) error {
	shares, queued, err := ix.pools.Shares(ctx, pool, wallet, block)
	if err != nil {
		return fmt.Errorf("%w: shares %s/%s: %w", ErrChainUnavailable, pool.Hex(), wallet.Hex(), err)
	}
	existing, err := ix.repos.Memberships.Get(ctx, pool.Hex(), wallet.Hex())
	if err != nil && !data.ErrorIsNoRows(err) {
		return fmt.Errorf("load membership: %w", err)
	}
	m := &models.PoolMembership{PoolAddress: pool.Hex(), Wallet: wallet.Hex(), CostBasisQuote: "0"}
	if existing != nil {
		m.CostBasisQuote = existing.CostBasisQuote
	}
	m.Shares, m.QueuedShares, m.LastBlock = shares.String(), queued.String(), block.Uint64()
	if err = ix.repos.Memberships.Upsert(ctx, m); err != nil {
		return fmt.Errorf("upsert membership: %w", err)
	}
	return nil
}

func (ix *Indexer) writeSnapshot(
	ctx context.Context, pool common.Address, block uint64, blockHash string, snap *chain.PoolSnapshot,
) error {
	_, err := ix.repos.Navs.InsertIfNew(ctx, &models.NavSnapshot{
		PoolAddress: pool.Hex(),
		Block:       block,
		BlockHash:   blockHash,
		NavPerShare: snap.NavPerShare.String(),
		Nav:         snap.Nav.String(),
		TotalShares: snap.TotalShares.String(),
		At:          time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("insert nav snapshot %s@%d: %w", pool.Hex(), block, err)
	}
	return nil
}

func (ix *Indexer) indexFill(ctx context.Context, lg types.Log) error {
	fill, err := chain.DecodeOrderMatched(ix.cfg.ChainID, lg)
	if err != nil {
		util.Log(ctx).WithError(err).WithField("block", lg.BlockNumber).Debug("indexer -- skipping fill log")
		return nil
	}
	_, err = ix.repos.Fills.InsertIfNew(ctx, &models.Fill{
		EventKey: fill.EventKey, MarketID: fill.MarketID, FillID: fill.FillID,
		Maker: fill.Maker, Taker: fill.Taker, TakerIsBuy: fill.TakerIsBuy,
		Price: fill.Price, BaseAmount: fill.BaseAmount, QuoteAmount: fill.QuoteAmount,
		TakerFee: fill.TakerFee, MakerFee: fill.MakerFee,
		Block: fill.Block, BlockHash: fill.BlockHash, TxHash: fill.TxHash,
	})
	if err != nil {
		return fmt.Errorf("insert fill %s: %w", fill.EventKey, err)
	}
	return nil
}

func (ix *Indexer) emit(ctx context.Context, pool common.Address, kind, eventKey string, block uint64) {
	if ix.emitter == nil {
		return
	}
	err := ix.emitter.Emit(ctx, PoolIndexedEventName, &socialtraderv1.PoolIndexed{
		Pool: pool.Hex(), Kind: kind, EventKey: eventKey, Block: block,
	})
	if err != nil {
		util.Log(ctx).WithError(err).WithField("event_key", eventKey).Warn("indexer -- could not emit pool event")
	}
}
