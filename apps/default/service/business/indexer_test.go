package business_test

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

type IndexerTestSuite struct {
	tests.BaseTestSuite
}

func TestIndexerTestSuite(t *testing.T) {
	suite.Run(t, new(IndexerTestSuite))
}

var (
	factoryAddr = common.HexToAddress("0x5555555555555555555555555555555555555555")
	poolAddr    = common.HexToAddress("0x5FbDB2315678afecb367f032d93F642f64180aa3")
	leaderAddr  = common.HexToAddress("0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266")
	memberAddr  = common.HexToAddress("0x70997970C51812dc3A010C7d01b50e0d17dc79C8")
	marketHash  = crypto.Keccak256Hash([]byte("S_USDC"))
)

type indexerFixture struct {
	ctx     context.Context
	chain   *fakeChain
	emitter *fakeEmitter
	repos   business.IndexerRepos
	indexer *business.Indexer
}

func (s *IndexerTestSuite) fixture(t *testing.T, dep *definition.DependencyOption, head uint64) *indexerFixture {
	ctx, svc := s.CreateService(t, dep)
	workMan, dbPool := s.GetRepoDeps(ctx, svc)
	repos := business.IndexerRepos{
		Store:       repository.NewIndexStore(dbPool),
		Pools:       repository.NewPoolRepository(ctx, dbPool, workMan),
		Memberships: repository.NewPoolMembershipRepository(ctx, dbPool, workMan),
		Events:      repository.NewPoolEventRepository(ctx, dbPool, workMan),
		Navs:        repository.NewNavSnapshotRepository(ctx, dbPool, workMan),
		Fills:       repository.NewFillRepository(ctx, dbPool, workMan),
		Cursors:     repository.NewIndexCursorRepository(ctx, dbPool, workMan),
	}
	fc := newFakeChain(head)
	fc.pools[poolAddr] = &poolState{
		nav: big.NewInt(1_000_000), navPerShare: big.NewInt(1_000_000_000_000_000_000),
		totalShares: big.NewInt(1_000_000), maxTvl: big.NewInt(100_000_000_000), leader: leaderAddr,
		feeBps: 1000, skinBps: 500, marketID: marketHash,
		shares: map[common.Address]map[uint64]*big.Int{}, queued: map[common.Address]map[uint64]*big.Int{},
	}
	emitter := &fakeEmitter{}
	return newIndexerFixture(ctx, fc, emitter, repos)
}

func newIndexerFixture(
	ctx context.Context, fc *fakeChain, emitter *fakeEmitter, repos business.IndexerRepos,
) *indexerFixture {
	return newIndexerFixtureDepth(ctx, fc, emitter, repos, 10)
}

func newIndexerFixtureDepth(
	ctx context.Context, fc *fakeChain, emitter *fakeEmitter, repos business.IndexerRepos, depth uint64,
) *indexerFixture {
	idx := business.NewIndexer(fc, business.IndexerConfig{
		ChainID: 31337, Factory: factoryAddr, Books: map[string]common.Address{"S_USDC": common.HexToAddress(bookAddr)},
		ReorgDepth: depth,
	}, repos, emitter)
	return &indexerFixture{ctx: ctx, chain: fc, emitter: emitter, repos: repos, indexer: idx}
}

// seedCreatedAndDeposit scripts PoolCreated at 10, a fill at 11 and a deposit at 12.
func (f *indexerFixture) seedCreatedAndDeposit() {
	pf, sp, ob := chain.PoolFactoryABI(), chain.StrategyPoolABI(), chain.OrderBookABI()
	f.chain.addLog(packEvent(pf.Events["PoolCreated"], factoryAddr, 10, 0,
		[]common.Hash{addrTopic(poolAddr), marketHash, addrTopic(leaderAddr)}, "room-1"))
	f.chain.addLog(packEvent(ob.Events["OrderMatched"], common.HexToAddress(bookAddr), 11, 0,
		[]common.Hash{marketHash, common.BigToHash(big.NewInt(1)), addrTopic(memberAddr)},
		leaderAddr, big.NewInt(1), true, big.NewInt(2_000_000), big.NewInt(1_000), big.NewInt(2_000), big.NewInt(2), big.NewInt(0)))
	f.chain.addLog(packEvent(sp.Events["Deposited"], poolAddr, 12, 0,
		[]common.Hash{addrTopic(memberAddr), addrTopic(memberAddr)},
		big.NewInt(500_000), big.NewInt(500_000), big.NewInt(1_000_000_000_000_000_000)))
	f.chain.pools[poolAddr].shares[memberAddr] = map[uint64]*big.Int{12: big.NewInt(500_000)}
}

func (f *indexerFixture) counts(t *testing.T) (events, navs, fills int) {
	t.Helper()
	evs, err := f.repos.Events.ListByPool(f.ctx, poolAddr.Hex(), 100)
	require.NoError(t, err)
	ns, err := f.repos.Navs.Series(f.ctx, poolAddr.Hex(), 0, 100)
	require.NoError(t, err)
	fs, err := f.repos.Fills.ListByMarket(f.ctx, marketHash.Hex(), 100)
	require.NoError(t, err)
	return len(evs), len(ns), len(fs)
}

func (s *IndexerTestSuite) TestIndexer_IndexesPoolCreatedThenDeposit() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()

		require.NoError(t, f.indexer.Poll(f.ctx))

		pool, err := f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "room-1", pool.RoomRef)
		require.Equal(t, leaderAddr.Hex(), common.HexToAddress(pool.Leader).Hex())
		require.Equal(t, marketHash.Hex(), pool.MarketID)
		require.Equal(t, uint16(1000), pool.PerformanceFeeBps)
		require.Equal(t, uint64(10), pool.CreatedBlock)

		member, err := f.repos.Memberships.Get(f.ctx, poolAddr.Hex(), memberAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "500000", member.Shares, "shares come from the pool view at the event block")
		require.Equal(t, uint64(12), member.LastBlock)

		events, navs, fills := f.counts(t)
		require.Equal(t, 2, events, "created + deposited")
		require.Equal(t, 2, navs, "one NAV snapshot per block that touched the pool")
		require.Equal(t, 1, fills)

		block, hash, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(20), block)
		require.Equal(t, f.chain.hash(20).Hex(), hash)

		require.ElementsMatch(t, []string{"created", "deposited"}, f.emitter.kindsSeen())
		latest, err := f.repos.Navs.Latest(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "1990000", latest.Mark, "the bounded mark is stored with every snapshot")
		require.Equal(t, "indexed", business.Tier(12, 20, 10))
		require.Equal(t, "finalized", business.Tier(10, 20, 10))
	})
}

func (s *IndexerTestSuite) TestIndexer_IsIdempotentOnReplay() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		require.NoError(t, f.indexer.Poll(f.ctx))
		e1, n1, f1 := f.counts(t)

		// Nothing new on chain: a second poll changes nothing.
		require.NoError(t, f.indexer.Poll(f.ctx))
		// Force a rescan of the same logs from genesis, as a redelivery would.
		require.NoError(t, f.repos.Cursors.Set(f.ctx, business.IndexCursorName, 0, ""))
		require.NoError(t, f.indexer.Poll(f.ctx))

		e2, n2, f2 := f.counts(t)
		require.Equal(t, [3]int{e1, n1, f1}, [3]int{e2, n2, f2}, "replaying the same logs must not duplicate rows")
		require.Len(t, f.emitter.kindsSeen(), 2, "events are emitted once per new row")
	})
}

func (s *IndexerTestSuite) TestIndexer_ReorgRewindsAndReindexes() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		require.NoError(t, f.indexer.Poll(f.ctx))
		_, _, hashBefore := func() (int, int, string) {
			_, h, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
			require.NoError(t, err)
			return 0, 0, h
		}()

		// The chain reorganises from block 12: the deposit at 12 never
		// happened and a different one lands at 19.
		f.chain.removeLogsAt(12)
		f.chain.reorg(12)
		sp := chain.StrategyPoolABI()
		f.chain.addLog(packEvent(sp.Events["Deposited"], poolAddr, 19, 0,
			[]common.Hash{addrTopic(memberAddr), addrTopic(memberAddr)},
			big.NewInt(250_000), big.NewInt(250_000), big.NewInt(1_000_000_000_000_000_000)))
		f.chain.pools[poolAddr].shares[memberAddr] = map[uint64]*big.Int{19: big.NewInt(250_000)}

		require.NoError(t, f.indexer.Poll(f.ctx))

		evs, err := f.repos.Events.ListByPool(f.ctx, poolAddr.Hex(), 100)
		require.NoError(t, err)
		blocks := []uint64{}
		for _, e := range evs {
			blocks = append(blocks, e.Block)
		}
		require.ElementsMatch(t, []uint64{10, 19}, blocks, "rows from the reorged height are gone, new logs indexed")

		member, err := f.repos.Memberships.Get(f.ctx, poolAddr.Hex(), memberAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "250000", member.Shares)

		_, hashAfter, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.NotEqual(t, hashBefore, hashAfter)
		require.Equal(t, f.chain.hash(20).Hex(), hashAfter)

		_, navs, fills := f.counts(t)
		require.Equal(t, 2, navs, "snapshot at 12 replaced by the one at 19")
		require.Equal(t, 1, fills, "the fill at 11 survived the rewind")
	})
}

func (s *IndexerTestSuite) TestIndexer_HeadBelowCursorRewindsLikeAReorg() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		require.NoError(t, f.indexer.Poll(f.ctx))

		// The node comes back shorter: blocks from 12 are different and the
		// head is 15, below the stored cursor of 20. The block at the cursor
		// does not exist, which is a reorg to resolve, not an outage.
		f.chain.removeLogsAt(12)
		f.chain.replaceFrom(12, 15)

		err := f.indexer.Poll(f.ctx)
		require.NoError(t, err, "a missing block at the cursor must be handled as a reorg")
		require.NotErrorIs(t, err, business.ErrChainUnavailable)

		evs, err := f.repos.Events.ListByPool(f.ctx, poolAddr.Hex(), 100)
		require.NoError(t, err)
		blocks := []uint64{}
		for _, e := range evs {
			blocks = append(blocks, e.Block)
		}
		require.ElementsMatch(t, []uint64{10}, blocks, "the deposit at 12 is gone; the created event at 10 stays")

		block, hash, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(15), block, "the cursor follows the new, lower head")
		require.Equal(t, f.chain.hash(15).Hex(), hash)
	})
}

func (s *IndexerTestSuite) TestIndexer_CursorFromAnotherChainIsRefusedClearly() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		repos := business.IndexerRepos{
			Store:       repository.NewIndexStore(dbPool),
			Pools:       repository.NewPoolRepository(ctx, dbPool, workMan),
			Memberships: repository.NewPoolMembershipRepository(ctx, dbPool, workMan),
			Events:      repository.NewPoolEventRepository(ctx, dbPool, workMan),
			Navs:        repository.NewNavSnapshotRepository(ctx, dbPool, workMan),
			Fills:       repository.NewFillRepository(ctx, dbPool, workMan),
			Cursors:     repository.NewIndexCursorRepository(ctx, dbPool, workMan),
		}
		fc := newFakeChain(60)
		fc.pools[poolAddr] = &poolState{
			nav: big.NewInt(1_000_000), navPerShare: big.NewInt(1_000_000_000_000_000_000),
			totalShares: big.NewInt(1_000_000), maxTvl: big.NewInt(100_000_000_000), leader: leaderAddr,
			feeBps: 1000, skinBps: 500, marketID: marketHash,
			shares: map[common.Address]map[uint64]*big.Int{}, queued: map[common.Address]map[uint64]*big.Int{},
		}
		f := newIndexerFixtureDepth(ctx, fc, &fakeEmitter{}, repos, 2)
		f.seedCreatedAndDeposit()
		require.NoError(t, f.indexer.Poll(f.ctx))

		// Every block is different and the chain is far shorter than the
		// cursor: the database belongs to another chain. The indexer must say
		// so (cursor reset required) instead of reporting the node as down.
		f.chain.replaceFrom(1, 8)

		err := f.indexer.Poll(f.ctx)
		require.ErrorIs(t, err, business.ErrReorgTooDeep)
		require.NotErrorIs(t, err, business.ErrChainUnavailable)
	})
}

func (s *IndexerTestSuite) TestIndexer_ChunksLargeRanges() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 4500)
		require.NoError(t, f.indexer.Poll(f.ctx))

		require.NotEmpty(t, f.chain.ranges)
		covered := uint64(0)
		for _, r := range f.chain.ranges {
			require.LessOrEqual(t, r[1]-r[0]+1, uint64(2000), "range %v exceeds the chunk size", r)
			if r[1] > covered {
				covered = r[1]
			}
		}
		require.Equal(t, uint64(4500), covered)

		block, _, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(4500), block)
	})
}

var pool2Addr = common.HexToAddress("0x9A676e781A523b5d0C0e43731313A708CB607508")

func (s *IndexerTestSuite) TestIndexer_RewindRecomputesMembershipsAndPools() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		// A second pool created inside the range that will reorganise.
		f.chain.pools[pool2Addr] = f.chain.pools[poolAddr]
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 15, 0,
			[]common.Hash{addrTopic(pool2Addr), marketHash, addrTopic(leaderAddr)}, "room-2"))
		require.NoError(t, f.indexer.Poll(f.ctx))

		member, err := f.repos.Memberships.Get(f.ctx, poolAddr.Hex(), memberAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "500000", member.Shares)
		_, err = f.repos.Pools.GetByAddress(f.ctx, pool2Addr.Hex())
		require.NoError(t, err)

		// The chain reorganises from block 12: neither the deposit nor the
		// second pool ever happened, and nothing replaces them.
		f.chain.removeLogsAt(12)
		f.chain.removeLogsAt(15)
		f.chain.reorg(12)
		f.chain.pools[poolAddr].shares[memberAddr] = map[uint64]*big.Int{}
		require.NoError(t, f.indexer.Poll(f.ctx))

		member, err = f.repos.Memberships.Get(f.ctx, poolAddr.Hex(), memberAddr.Hex())
		if err == nil {
			require.Equal(t, "0", member.Shares, "the orphaned deposit must not leave shares behind")
		} else {
			require.True(t, data.ErrorIsNoRows(err), "unexpected error %v", err)
		}
		holders, err := f.repos.Memberships.CountHolders(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.Zero(t, holders)

		_, err = f.repos.Pools.GetByAddress(f.ctx, pool2Addr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "a pool created in the orphaned range is gone, got %v", err)
		pool1, err := f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.NoError(t, err, "a pool created before the rewind survives")
		require.Equal(t, uint64(10), pool1.CreatedBlock)
	})
}

func (s *IndexerTestSuite) TestIndexer_DoesNotSaveCursorWhenHeadHashChangesMidScan() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		// Block 12 is replaced while the scan is already under way.
		f.chain.afterFilter = func() { f.chain.reorg(12) }

		err := f.indexer.Poll(f.ctx)
		require.Error(t, err, "a scan that raced a reorg must not be committed")

		block, hash, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Zero(t, block)
		require.Empty(t, hash)
		events, navs, fills := f.counts(t)
		require.Zero(t, events+navs+fills, "nothing from the discarded batch is written")
		require.Empty(t, f.emitter.kindsSeen())

		// The next poll sees a settled chain and indexes it.
		require.NoError(t, f.indexer.Poll(f.ctx))
		events, _, _ = f.counts(t)
		require.Equal(t, 2, events)
	})
}

// failingNavStore wraps an IndexStore so nav snapshot writes fail.
type failingNavStore struct {
	repository.IndexStore
}

type failingNavWriter struct {
	repository.IndexWriter
}

func (w failingNavWriter) InsertNavIfNew(_ context.Context, _ *models.NavSnapshot) (bool, error) {
	return false, errors.New("injected: nav snapshot write failed")
}

func (s failingNavStore) Transaction(
	ctx context.Context, fn func(ctx context.Context, w repository.IndexWriter) error,
) error {
	return s.IndexStore.Transaction(ctx, func(ctx context.Context, w repository.IndexWriter) error {
		return fn(ctx, failingNavWriter{IndexWriter: w})
	})
}

func (s *IndexerTestSuite) TestIndexer_DerivedWritesRollBackWhenSnapshotWriteFails() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		repos := f.repos
		repos.Store = failingNavStore{IndexStore: repos.Store}
		broken := newIndexerFixture(f.ctx, f.chain, f.emitter, repos)

		err := broken.indexer.Poll(f.ctx)
		require.ErrorContains(t, err, "injected")

		events, navs, _ := f.counts(t)
		require.Zero(t, events, "the event row rolls back with its derived writes")
		require.Zero(t, navs)
		_, err = f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "the pool row rolls back too, got %v", err)
		block, _, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Zero(t, block)
		require.Empty(t, f.emitter.kindsSeen(), "nothing is emitted for rows that were not committed")
	})
}

// txReadRecorder wraps an IndexStore and records which handle the rewind's
// reads went through: the store (replica) or the transaction writer.
type txReadRecorder struct {
	repository.IndexStore
	mu         sync.Mutex
	storeReads int
	txReads    int
}

type txReadWriter struct {
	repository.IndexWriter
	rec *txReadRecorder
}

func (r *txReadRecorder) Transaction(
	ctx context.Context, fn func(ctx context.Context, w repository.IndexWriter) error,
) error {
	return r.IndexStore.Transaction(ctx, func(ctx context.Context, w repository.IndexWriter) error {
		return fn(ctx, txReadWriter{IndexWriter: w, rec: r})
	})
}

func (w txReadWriter) PoolsTouchedFrom(ctx context.Context, block uint64) ([]string, error) {
	w.rec.mu.Lock()
	w.rec.txReads++
	w.rec.mu.Unlock()
	return w.IndexWriter.PoolsTouchedFrom(ctx, block)
}

func (w txReadWriter) MembershipsTouchedFrom(ctx context.Context, block uint64) ([]*models.PoolMembership, error) {
	w.rec.mu.Lock()
	w.rec.txReads++
	w.rec.mu.Unlock()
	return w.IndexWriter.MembershipsTouchedFrom(ctx, block)
}

func (s *IndexerTestSuite) TestIndexer_RewindReadsOnPrimaryWithinTransaction() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		rec := &txReadRecorder{IndexStore: f.repos.Store}
		repos := f.repos
		repos.Store = rec
		fx := newIndexerFixture(f.ctx, f.chain, f.emitter, repos)
		require.NoError(t, fx.indexer.Poll(f.ctx))

		f.chain.removeLogsAt(12)
		f.chain.reorg(12)
		f.chain.pools[poolAddr].shares[memberAddr] = map[uint64]*big.Int{}
		require.NoError(t, fx.indexer.Poll(f.ctx))

		require.Equal(t, 2, rec.txReads, "touched pools and memberships are read on the transaction handle")
		require.Zero(t, rec.storeReads)
		holders, err := f.repos.Memberships.CountHolders(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.Zero(t, holders)
	})
}

// failingCursorStore makes SetCursor fail so the rewind transaction rolls back.
type failingCursorStore struct {
	repository.IndexStore
}

type failingCursorWriter struct {
	repository.IndexWriter
}

func (failingCursorWriter) SetCursor(context.Context, string, uint64, string) error {
	return errors.New("injected: cursor write failed")
}

func (s failingCursorStore) Transaction(
	ctx context.Context, fn func(ctx context.Context, w repository.IndexWriter) error,
) error {
	return s.IndexStore.Transaction(ctx, func(ctx context.Context, w repository.IndexWriter) error {
		return fn(ctx, failingCursorWriter{IndexWriter: w})
	})
}

func (s *IndexerTestSuite) TestIndexer_RewindMovesCursorAtomically() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		require.NoError(t, f.indexer.Poll(f.ctx))
		_, hashBefore, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)

		f.chain.removeLogsAt(12)
		f.chain.reorg(12)
		// The replacement history has a deposit at 15; reading its snapshot
		// fails because the node goes away right after the rewind's own
		// reads, so only the rewind transaction commits.
		f.chain.addLog(packEvent(chain.StrategyPoolABI().Events["Deposited"], poolAddr, 15, 0,
			[]common.Hash{addrTopic(memberAddr), addrTopic(memberAddr)},
			big.NewInt(250_000), big.NewInt(250_000), big.NewInt(1_000_000_000_000_000_000)))
		f.chain.pools[poolAddr].shares[memberAddr] = map[uint64]*big.Int{15: big.NewInt(250_000)}
		f.chain.afterFilter = func() { f.chain.callErr = errors.New("rpc down") }
		require.Error(t, f.indexer.Poll(f.ctx))

		block, hash, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(11), block, "the fill stored at 11 still matches the chain, so the rewind goes to 12 and the cursor to 11")
		require.Equal(t, f.chain.hash(11).Hex(), hash)
		events, _, _ := f.counts(t)
		require.Equal(t, 1, events, "rows from the rewind height onwards are gone; the created event at 10 stays")

		// With the node back the scan resumes from the rewound cursor.
		f.chain.callErr = nil
		require.NoError(t, f.indexer.Poll(f.ctx))
		block, hashAfterResume, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(20), block)
		require.NotEqual(t, hashBefore, hashAfterResume, "the cursor carries the post-reorg head hash")
		events, _, _ = f.counts(t)
		require.Equal(t, 2, events, "the created event survives, the orphaned deposit is gone, the new one is indexed")

		// A rewind whose transaction fails leaves the cursor untouched.
		f.chain.reorg(15)
		repos := f.repos
		repos.Store = failingCursorStore{IndexStore: repos.Store}
		broken := newIndexerFixture(f.ctx, f.chain, f.emitter, repos)
		require.ErrorContains(t, broken.indexer.Poll(f.ctx), "injected")
		block, hash, err = f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(20), block)
		require.Equal(t, hashAfterResume, hash, "a failed rewind transaction changes nothing")
		events, _, _ = f.counts(t)
		require.Equal(t, 2, events, "nothing was deleted either")
	})
}

func (s *IndexerTestSuite) TestIndexer_RewindPreservesRoomVerification() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		require.NoError(t, f.indexer.Poll(f.ctx))
		require.NoError(t, f.repos.Pools.SetRoomVerified(f.ctx, poolAddr.Hex(), true))

		// A reorg that reaches back past the pool's creation block but keeps
		// the PoolCreated log: the pool is re-indexed and stays verified.
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx))
		pool, err := f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.True(t, pool.RoomVerified, "a room binding the service verified survives a rewind")
		require.Equal(t, "room-1", pool.RoomRef)
		require.False(t, pool.Orphaned)

		// A reorg that drops the PoolCreated log orphans the pool: it is no
		// longer served, and its room is free for a new pool.
		f.chain.removeLogsAt(10)
		f.chain.removeLogsAt(12)
		f.chain.reorg(10)
		f.chain.pools[poolAddr].shares[memberAddr] = map[uint64]*big.Int{}
		require.NoError(t, f.indexer.Poll(f.ctx))
		_, err = f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "an orphaned pool is not served, got %v", err)
		_, err = f.repos.Pools.GetByRoomRef(f.ctx, "room-1")
		require.True(t, data.ErrorIsNoRows(err))
		list, err := f.repos.Pools.ListActive(f.ctx)
		require.NoError(t, err)
		require.Empty(t, list)
	})
}

func (s *IndexerTestSuite) TestIndexer_DeepReorgWalksBackToMatchingHash() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		fx := newIndexerFixtureDepth(f.ctx, f.chain, f.emitter, f.repos, 2)
		f.seedCreatedAndDeposit()
		require.NoError(t, fx.indexer.Poll(f.ctx))

		// The chain replaces everything from block 11: far deeper than the
		// reorg depth of 2 below the cursor at 20. The stored hash at 12 and
		// 11 no longer match the chain; the one at 10 does, so the rewind
		// goes to 11.
		f.chain.reorg(11)
		require.NoError(t, fx.indexer.Poll(f.ctx))
		evs, err := f.repos.Events.ListByPool(f.ctx, poolAddr.Hex(), 10)
		require.NoError(t, err)
		require.Len(t, evs, 2)
		for _, e := range evs {
			require.Equal(t, f.chain.hash(e.Block).Hex(), e.BlockHash, "re-indexed rows carry the chain's current hash")
		}
		fills, err := f.repos.Fills.ListByMarket(f.ctx, marketHash.Hex(), 10)
		require.NoError(t, err)
		require.Len(t, fills, 1)
		require.Equal(t, f.chain.hash(11).Hex(), fills[0].BlockHash)

		// A reorg older than 10*ReorgDepth below the cursor is refused rather
		// than silently accepted: nothing is deleted and the poll errors.
		f.chain.head = 100
		require.NoError(t, fx.indexer.Poll(f.ctx))
		f.chain.reorg(11)
		err = fx.indexer.Poll(f.ctx)
		require.ErrorIs(t, err, business.ErrReorgTooDeep)
		evs, err = f.repos.Events.ListByPool(f.ctx, poolAddr.Hex(), 10)
		require.NoError(t, err)
		require.Len(t, evs, 2, "a refused rewind changes nothing")
	})
}

func (s *IndexerTestSuite) TestIndexer_BackfillDoesNotEmitCards() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 200)
		f.seedCreatedAndDeposit() // blocks 10-12, far behind head 200
		f.chain.addLog(packEvent(chain.StrategyPoolABI().Events["Deposited"], poolAddr, 195, 0,
			[]common.Hash{addrTopic(memberAddr), addrTopic(memberAddr)},
			big.NewInt(1), big.NewInt(1), big.NewInt(1_000_000_000_000_000_000)))
		f.chain.pools[poolAddr].shares[memberAddr][195] = big.NewInt(500_001)
		require.NoError(t, f.indexer.Poll(f.ctx))

		events, _, _ := f.counts(t)
		require.Equal(t, 3, events, "history is indexed in full")
		require.Equal(t, []string{"deposited"}, f.emitter.kindsSeen(),
			"only events within 3*ReorgDepth blocks of the head are announced; a backfill posts no cards")
	})
}

func (s *IndexerTestSuite) TestIndexer_RoomVerificationDropsWhenBindingChanges() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		require.NoError(t, f.indexer.Poll(f.ctx))
		require.NoError(t, f.repos.Pools.SetRoomVerified(f.ctx, poolAddr.Hex(), true))

		// The chain replaces the pool's creation with one bound to another room.
		f.chain.removeLogsAt(10)
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 10, 0,
			[]common.Hash{addrTopic(poolAddr), marketHash, addrTopic(leaderAddr)}, "room-other"))
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx))
		pool, err := f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "room-other", pool.RoomRef)
		require.False(t, pool.RoomVerified, "trust was given to the old room binding, not this one")

		// Same binding again: a reorg that keeps room and leader keeps the trust.
		require.NoError(t, f.repos.Pools.SetRoomVerified(f.ctx, poolAddr.Hex(), true))
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx))
		pool, err = f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.True(t, pool.RoomVerified)

		// A different leader drops it too.
		f.chain.removeLogsAt(10)
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 10, 0,
			[]common.Hash{addrTopic(poolAddr), marketHash, addrTopic(memberAddr)}, "room-other"))
		f.chain.pools[poolAddr].leader = memberAddr
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx))
		pool, err = f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.False(t, pool.RoomVerified)
	})
}

func (s *IndexerTestSuite) TestIndexer_UnorphanCollisionDoesNotStallBatch() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.chain.pools[pool2Addr] = f.chain.pools[poolAddr]
		f.seedCreatedAndDeposit() // pool A, room-1, block 10; never verified here:
		// this test is the neither-verified path, where chain order decides.
		require.NoError(t, f.indexer.Poll(f.ctx))

		// Reorg: A's creation is gone; B takes room-1 at the same block.
		f.chain.removeLogsAt(10)
		f.chain.removeLogsAt(12)
		f.chain.pools[poolAddr].shares[memberAddr] = map[uint64]*big.Int{}
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 10, 1,
			[]common.Hash{addrTopic(pool2Addr), marketHash, addrTopic(leaderAddr)}, "room-1"))
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx))
		live, err := f.repos.Pools.GetByRoomRef(f.ctx, "room-1")
		require.NoError(t, err)
		require.Equal(t, pool2Addr.Hex(), common.HexToAddress(live.Address).Hex())
		_, err = f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "A is orphaned")

		// Reorg again: both creations are on chain in block 10, A at log 0,
		// B at log 1. Un-orphaning A would collide with live B on room-1;
		// the newer (higher log index) stays live and the batch commits.
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 10, 0,
			[]common.Hash{addrTopic(poolAddr), marketHash, addrTopic(leaderAddr)}, "room-1"))
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx), "a room collision is resolved, never a stalled batch")
		live, err = f.repos.Pools.GetByRoomRef(f.ctx, "room-1")
		require.NoError(t, err)
		require.Equal(t, pool2Addr.Hex(), common.HexToAddress(live.Address).Hex(), "the newer pool keeps the room")
		_, err = f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "the older pool stays orphaned")
		block, _, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(20), block, "the batch committed")

		// The reverse: a newer creation displaces an older live holder.
		f.chain.removeLogsAt(10)
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 10, 0,
			[]common.Hash{addrTopic(pool2Addr), marketHash, addrTopic(leaderAddr)}, "room-1"))
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 11, 0,
			[]common.Hash{addrTopic(poolAddr), marketHash, addrTopic(leaderAddr)}, "room-1"))
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx))
		live, err = f.repos.Pools.GetByRoomRef(f.ctx, "room-1")
		require.NoError(t, err)
		require.Equal(t, poolAddr.Hex(), common.HexToAddress(live.Address).Hex(), "created later wins the room")
		require.False(t, live.RoomVerified, "a displaced-and-revived pool carries no trust")
		_, err = f.repos.Pools.GetByAddress(f.ctx, pool2Addr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "the displaced holder is orphaned")
	})
}

func (s *IndexerTestSuite) TestIndexer_UnverifiedNewcomerNeverDisplacesVerifiedHolder() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.chain.pools[pool2Addr] = f.chain.pools[poolAddr]
		// Pool B holds room-1, created at block 10, and the service verified it.
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 10, 1,
			[]common.Hash{addrTopic(pool2Addr), marketHash, addrTopic(leaderAddr)}, "room-1"))
		require.NoError(t, f.indexer.Poll(f.ctx))
		require.NoError(t, f.repos.Pools.SetRoomVerified(f.ctx, pool2Addr.Hex(), true))

		// A newer, unverified creation for the same room appears on chain.
		f.chain.head = 30
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 25, 0,
			[]common.Hash{addrTopic(poolAddr), marketHash, addrTopic(leaderAddr)}, "room-1"))
		require.NoError(t, f.indexer.Poll(f.ctx), "the collision is resolved, the batch commits")

		live, err := f.repos.Pools.GetByRoomRef(f.ctx, "room-1")
		require.NoError(t, err)
		require.Equal(t, pool2Addr.Hex(), common.HexToAddress(live.Address).Hex(), "a verified holder is never displaced")
		require.True(t, live.RoomVerified)
		_, err = f.repos.Pools.GetByAddress(f.ctx, poolAddr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "the unverified newcomer is left orphaned")
		block, _, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(30), block)
	})
}

func (s *IndexerTestSuite) TestIndexer_InBatchVerifiedHolderNotDisplaced() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.chain.pools[pool2Addr] = f.chain.pools[poolAddr]
		f.seedCreatedAndDeposit() // pool A, room-1, block 10 log 0
		require.NoError(t, f.indexer.Poll(f.ctx))
		require.NoError(t, f.repos.Pools.SetRoomVerified(f.ctx, poolAddr.Hex(), true))

		// A reorg rewinds past A's creation; the replacement history re-creates
		// A (same room and leader) and adds an unverified, chain-newer B for
		// the same room in the very same block, so both land in one batch.
		f.chain.addLog(packEvent(chain.PoolFactoryABI().Events["PoolCreated"], factoryAddr, 10, 1,
			[]common.Hash{addrTopic(pool2Addr), marketHash, addrTopic(leaderAddr)}, "room-1"))
		f.chain.reorg(10)
		require.NoError(t, f.indexer.Poll(f.ctx))

		live, err := f.repos.Pools.GetByRoomRef(f.ctx, "room-1")
		require.NoError(t, err)
		require.Equal(t, poolAddr.Hex(), common.HexToAddress(live.Address).Hex(),
			"a verified pool re-indexed in the same batch is never displaced on chain ordering alone")
		require.True(t, live.RoomVerified, "and it keeps its trust")
		_, err = f.repos.Pools.GetByAddress(f.ctx, pool2Addr.Hex())
		require.True(t, data.ErrorIsNoRows(err), "the unverified newcomer is orphaned")
	})
}
