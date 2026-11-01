package business_test

import (
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/tests"
)

type CardsTestSuite struct {
	tests.BaseTestSuite
}

func TestCardsTestSuite(t *testing.T) {
	suite.Run(t, new(CardsTestSuite))
}

func (s *CardsTestSuite) TestCards_NavCardRateLimited() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		pf := newPoolFixture(t, ctx, dbPool, workMan)
		pf.head.block = 20
		pf.seedPool(t, 5, 6)
		fake := chat.NewFake()
		now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		cards := business.NewCards(pf.repos.Pools, pf.svc, fake, time.Hour)
		cards.SetClock(func() time.Time { return now })

		require.NoError(t, cards.PostNav(ctx, poolAddr.Hex()))
		require.NoError(t, cards.PostNav(ctx, poolAddr.Hex()))
		require.Len(t, fake.Posts(), 1, "at most one NAV card per pool per interval")
		card := fake.Posts()[0].Card
		require.Equal(t, chat.KindPoolNav, card.Kind)
		require.Equal(t, roomID, fake.Posts()[0].RoomID, "cards go to the pool's room")
		for _, k := range []string{"pool", "nav", "nav_per_share", "return_bps", "tier", "as_of_block"} {
			require.Contains(t, card.Fields, k)
		}
		require.Equal(t, "1000", card.Fields["return_bps"], "1.0 -> 1.1 per share")

		pool, err := pf.repos.Pools.GetByAddress(ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.NotNil(t, pool.LastNavCardAt)

		now = now.Add(59 * time.Minute)
		require.NoError(t, cards.PostNav(ctx, poolAddr.Hex()))
		require.Len(t, fake.Posts(), 1)

		now = now.Add(2 * time.Minute)
		require.NoError(t, cards.PostNav(ctx, poolAddr.Hex()))
		require.Len(t, fake.Posts(), 2, "the next card is posted once the interval has passed")

		// Force bypasses the interval (a leader order always refreshes NAV).
		require.NoError(t, cards.PostNavNow(ctx, poolAddr.Hex()))
		require.Len(t, fake.Posts(), 3)
	})
}

func (s *CardsTestSuite) TestCards_FillCardFromLeaderOrder() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		pf := newPoolFixture(t, ctx, dbPool, workMan)
		pf.head.block = 20
		pf.seedPool(t, 5)
		fake := chat.NewFake()
		cards := business.NewCards(pf.repos.Pools, pf.svc, fake, time.Hour)

		event := &models.PoolEvent{PoolAddress: poolAddr.Hex(), Kind: models.PoolEventLeaderOrder, Block: 7,
			TxHash: "0xtx", Payload: data.JSONMap{"isBid": true, "price": "2000000",
				"baseAmount": "1000000000000000000", "orderId": "3", "ioc": false}}
		require.NoError(t, cards.PostFill(ctx, event))
		posts := fake.Posts()
		require.Len(t, posts, 1)
		require.Equal(t, chat.KindPoolFill, posts[0].Card.Kind)
		require.Equal(t, "buy", posts[0].Card.Fields["side"])
		require.Equal(t, "2000000", posts[0].Card.Fields["price"])
		require.Equal(t, "1000000000000000000", posts[0].Card.Fields["base_amount"])
		require.Equal(t, "2000000", posts[0].Card.Fields["quote_amount"], "price * base / 1e18")
		require.Equal(t, "0xtx", posts[0].Card.Fields["tx_hash"])
		require.Equal(t, uint64(7), posts[0].Card.Fields["block"])
	})
}

func TestCards_RoomCardsCarryNoMemberHoldings(t *testing.T) {
	pool := &models.Pool{Address: poolAddr.Hex(), RoomRef: roomID}
	leave := business.LeavePromptCard(pool)
	require.Equal(t, chat.KindPoolLeavePrompt, leave.Kind)
	require.Equal(t, map[string]any{
		"pool":        poolAddr.Hex(),
		"room_ref":    roomID,
		"redeem_path": "/v1/pools/" + poolAddr.Hex() + "/prepare-redeem",
	}, leave.Fields, "a leave prompt names the pool and the redeem path only")

	join := business.JoinPromptCard(business.PoolView{Pool: pool, MemberCount: 3}, "S/USDC")
	for _, forbidden := range []string{"wallet_linked", "wallet", "shares", "value_quote"} {
		require.NotContains(t, join.Fields, forbidden)
	}
	require.Equal(t, int64(3), join.Fields["member_count"])
}

func (s *CardsTestSuite) TestCards_SkipUnverifiedRoom() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		pf := newPoolFixture(t, ctx, dbPool, workMan)
		pf.seedPool(t, 5)
		require.NoError(t, pf.repos.Pools.SetRoomVerified(ctx, poolAddr.Hex(), false))
		fake := chat.NewFake()
		cards := business.NewCards(pf.repos.Pools, pf.svc, fake, time.Hour)

		require.NoError(t, cards.PostNav(ctx, poolAddr.Hex()))
		require.NoError(t, cards.PostNavNow(ctx, poolAddr.Hex()))
		require.NoError(t, cards.PostFill(ctx, &models.PoolEvent{PoolAddress: poolAddr.Hex(),
			Kind: models.PoolEventLeaderOrder, Payload: data.JSONMap{"price": "1", "baseAmount": "1"}}))
		require.Empty(t, fake.Posts(), "no card reaches a room whose binding was never verified")
	})
}

func (s *CardsTestSuite) TestCards_SkipsStaleFill() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		pf := newPoolFixture(t, ctx, dbPool, workMan)
		pf.head.block = 500
		pf.seedPool(t, 5)
		fake := chat.NewFake()
		cards := business.NewCards(pf.repos.Pools, pf.svc, fake, time.Hour)
		old := &models.PoolEvent{PoolAddress: poolAddr.Hex(), Kind: models.PoolEventLeaderOrder, Block: 7,
			TxHash: "0xold", Payload: data.JSONMap{"isBid": true, "price": "1", "baseAmount": "1"}}
		require.NoError(t, cards.PostFill(ctx, old))
		require.Empty(t, fake.Posts(), "a fill older than 3*ReorgDepth blocks is history, not news")
		recent := &models.PoolEvent{PoolAddress: poolAddr.Hex(), Kind: models.PoolEventLeaderOrder, Block: 495,
			TxHash: "0xnew", Payload: data.JSONMap{"isBid": true, "price": "1", "baseAmount": "1"}}
		require.NoError(t, cards.PostFill(ctx, recent))
		require.Len(t, fake.Posts(), 1)
	})
}
