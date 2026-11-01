package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
)

type PoolEventRepositoryTestSuite struct {
	tests.BaseTestSuite
}

func TestPoolEventRepositoryTestSuite(t *testing.T) {
	suite.Run(t, new(PoolEventRepositoryTestSuite))
}

func (s *PoolEventRepositoryTestSuite) withRepos(
	testFunc func(t *testing.T, ctx context.Context, events repository.PoolEventRepository,
		navs repository.NavSnapshotRepository, fills repository.FillRepository),
) {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		testFunc(t, ctx,
			repository.NewPoolEventRepository(ctx, dbPool, workMan),
			repository.NewNavSnapshotRepository(ctx, dbPool, workMan),
			repository.NewFillRepository(ctx, dbPool, workMan))
	})
}

func poolEvent(key string, block uint64) *models.PoolEvent {
	return &models.PoolEvent{
		EventKey:    key,
		PoolAddress: "0x00000000000000000000000000000000000000aa",
		Kind:        models.PoolEventDeposited,
		Block:       block,
		BlockHash:   "0xhash",
		TxHash:      "0xtx",
		LogIndex:    1,
		Payload:     map[string]any{"assets": "100"},
		At:          time.Now(),
	}
}

func (s *PoolEventRepositoryTestSuite) TestPoolEvent_InsertIfNewIsIdempotent() {
	s.withRepos(func(t *testing.T, ctx context.Context, events repository.PoolEventRepository,
		_ repository.NavSnapshotRepository, _ repository.FillRepository) {
		inserted, err := events.InsertIfNew(ctx, poolEvent("1:0xtx:1", 10))
		require.NoError(t, err)
		require.True(t, inserted, "first insert is new")

		inserted, err = events.InsertIfNew(ctx, poolEvent("1:0xtx:1", 10))
		require.NoError(t, err)
		require.False(t, inserted, "replaying the same chain log must not insert again")

		rows, err := events.ListByPool(ctx, "0x00000000000000000000000000000000000000AA", 10)
		require.NoError(t, err)
		require.Len(t, rows, 1)
	})
}

func (s *PoolEventRepositoryTestSuite) TestPoolEvent_DeleteFromBlockRemovesLaterRows() {
	s.withRepos(func(t *testing.T, ctx context.Context, events repository.PoolEventRepository,
		navs repository.NavSnapshotRepository, fills repository.FillRepository) {
		for i, block := range []uint64{5, 10, 11, 20} {
			_, err := events.InsertIfNew(ctx, poolEvent("1:0xtx:"+string(rune('a'+i)), block))
			require.NoError(t, err)
			require.NoError(t, navs.Create(ctx, &models.NavSnapshot{
				PoolAddress: "0x00000000000000000000000000000000000000aa", Block: block, BlockHash: "0xh",
				NavPerShare: "1", Nav: "1", TotalShares: "1", At: time.Now(),
			}))
			_, err = fills.InsertIfNew(ctx, &models.Fill{
				EventKey: "1:0xfill:" + string(rune('a'+i)), MarketID: "0xm", Maker: "0xmk", Taker: "0xtk",
				Price: "1", BaseAmount: "1", QuoteAmount: "1", Block: block, BlockHash: "0xh", TxHash: "0xfill",
			})
			require.NoError(t, err)
		}

		require.NoError(t, events.DeleteFromBlock(ctx, 10))
		require.NoError(t, navs.DeleteFromBlock(ctx, 10))
		require.NoError(t, fills.DeleteFromBlock(ctx, 10))

		rows, err := events.ListByPool(ctx, "0x00000000000000000000000000000000000000aa", 10)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, uint64(5), rows[0].Block)

		series, err := navs.Series(ctx, "0x00000000000000000000000000000000000000aa", 0, 10)
		require.NoError(t, err)
		require.Len(t, series, 1)

		fillRows, err := fills.ListByMarket(ctx, "0xm", 10)
		require.NoError(t, err)
		require.Len(t, fillRows, 1)

		// A rewound block can be indexed again.
		inserted, err := events.InsertIfNew(ctx, poolEvent("1:0xtx:b", 10))
		require.NoError(t, err)
		require.True(t, inserted, "rows deleted on rewind must be insertable again")
	})
}

func (s *PoolEventRepositoryTestSuite) TestNavSnapshot_SeriesIsOrderedAndBounded() {
	s.withRepos(func(t *testing.T, ctx context.Context, _ repository.PoolEventRepository,
		navs repository.NavSnapshotRepository, _ repository.FillRepository) {
		for _, block := range []uint64{30, 10, 20} {
			require.NoError(t, navs.Create(ctx, &models.NavSnapshot{
				PoolAddress: "0xpool", Block: block, BlockHash: "0xh",
				NavPerShare: "1", Nav: "1", TotalShares: "1", At: time.Now(),
			}))
		}
		// Series is the latest window at or after fromBlock, in block order.
		series, err := navs.Series(ctx, "0xpool", 15, 1)
		require.NoError(t, err)
		require.Len(t, series, 1)
		require.Equal(t, uint64(30), series[0].Block, "a limit keeps the latest snapshots, not the oldest")
		series, err = navs.Series(ctx, "0xpool", 15, 5)
		require.NoError(t, err)
		require.Len(t, series, 2)
		require.Equal(t, uint64(20), series[0].Block)
		require.Equal(t, uint64(30), series[1].Block)

		latest, err := navs.Latest(ctx, "0xpool")
		require.NoError(t, err)
		require.Equal(t, uint64(30), latest.Block)
	})
}
