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
	idx := business.NewIndexer(fc, business.IndexerConfig{
		ChainID: 31337, Factory: factoryAddr, Books: map[string]common.Address{"S_USDC": common.HexToAddress(bookAddr)},
		ReorgDepth: 10,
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
		// The rescan after the rewind fails: the node goes away right after
		// the rewind's own reads, so only the rewind transaction commits.
		f.chain.afterFilter = func() { f.chain.callErr = errors.New("rpc down") }
		require.Error(t, f.indexer.Poll(f.ctx))

		block, hash, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(9), block, "the cursor moves to rewindTo-1 (20 - 10 - 1) with the rewind")
		require.Equal(t, f.chain.hash(9).Hex(), hash)
		events, _, _ := f.counts(t)
		require.Zero(t, events, "rows from the rewind height onwards are gone")

		// With the node back the scan resumes from the rewound cursor.
		f.chain.callErr = nil
		require.NoError(t, f.indexer.Poll(f.ctx))
		block, hashAfterResume, err := f.repos.Cursors.Get(f.ctx, business.IndexCursorName)
		require.NoError(t, err)
		require.Equal(t, uint64(20), block)
		require.NotEqual(t, hashBefore, hashAfterResume, "the cursor carries the post-reorg head hash")
		events, _, _ = f.counts(t)
		require.Equal(t, 1, events, "the created event is re-indexed; the orphaned deposit is not")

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
		require.Equal(t, 1, events, "nothing was deleted either")
	})
}
