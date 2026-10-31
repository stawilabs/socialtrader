package business_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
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
