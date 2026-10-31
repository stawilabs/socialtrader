package repository_test

import (
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
)

type ChatFactRepositoryTestSuite struct {
	tests.BaseTestSuite
}

func TestChatFactRepositoryTestSuite(t *testing.T) {
	suite.Run(t, new(ChatFactRepositoryTestSuite))
}

func (s *ChatFactRepositoryTestSuite) TestChatFact_InsertIfNew() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		facts := repository.NewChatFactRepository(ctx, dbPool, workMan)

		eventID := util.IDString()
		fact := &models.ChatFact{EventID: eventID, RoomID: "room-1", PoolAddress: "0xpool",
			Action: "ROOM_CHANGE_ACTION_MEMBER_ADDED", ReceivedAt: time.Now()}
		inserted, err := facts.InsertIfNew(ctx, fact)
		require.NoError(t, err)
		require.True(t, inserted)

		inserted, err = facts.InsertIfNew(ctx, &models.ChatFact{EventID: eventID, RoomID: "room-1",
			ReceivedAt: time.Now()})
		require.NoError(t, err)
		require.False(t, inserted, "a redelivered fact is recorded once")

		require.NoError(t, facts.MarkHandled(ctx, eventID, "chat unavailable"))
		got, err := facts.GetByEventID(ctx, eventID)
		require.NoError(t, err)
		require.True(t, got.Handled)
		require.Equal(t, "chat unavailable", got.LastError)
	})
}

func (s *ChatFactRepositoryTestSuite) TestIndexCursor_GetSetRoundTrip() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		cursors := repository.NewIndexCursorRepository(ctx, dbPool, workMan)

		block, hash, err := cursors.Get(ctx, "pools")
		require.NoError(t, err)
		require.Zero(t, block)
		require.Empty(t, hash, "an unknown cursor reads as the genesis")

		require.NoError(t, cursors.Set(ctx, "pools", 42, "0xabc"))
		require.NoError(t, cursors.Set(ctx, "pools", 43, "0xdef"))
		block, hash, err = cursors.Get(ctx, "pools")
		require.NoError(t, err)
		require.Equal(t, uint64(43), block)
		require.Equal(t, "0xdef", hash)
	})
}

func (s *ChatFactRepositoryTestSuite) TestPoolMembership_UpsertAndList() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		members := repository.NewPoolMembershipRepository(ctx, dbPool, workMan)

		require.NoError(t, members.Upsert(ctx, &models.PoolMembership{PoolAddress: "0xPool", Wallet: "0xAbC",
			Shares: "10", QueuedShares: "0", CostBasisQuote: "10", LastBlock: 1}))
		require.NoError(t, members.Upsert(ctx, &models.PoolMembership{PoolAddress: "0xpool", Wallet: "0xabc",
			Shares: "25", QueuedShares: "5", CostBasisQuote: "25", LastBlock: 2}))
		require.NoError(t, members.Upsert(ctx, &models.PoolMembership{PoolAddress: "0xpool", Wallet: "0xdef",
			Shares: "0", QueuedShares: "0", CostBasisQuote: "0", LastBlock: 2}))

		list, err := members.ListByPool(ctx, "0xpool")
		require.NoError(t, err)
		require.Len(t, list, 2)

		got, err := members.Get(ctx, "0xPOOL", "0xABC")
		require.NoError(t, err)
		require.Equal(t, "25", got.Shares)
		require.Equal(t, "5", got.QueuedShares)
		require.Equal(t, uint64(2), got.LastBlock)

		holders, err := members.CountHolders(ctx, "0xpool")
		require.NoError(t, err)
		require.Equal(t, int64(1), holders, "only wallets with shares > 0 count as members")
	})
}
