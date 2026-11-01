package business_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
)

type ChatLinkTestSuite struct {
	tests.BaseTestSuite
}

func TestChatLinkTestSuite(t *testing.T) {
	suite.Run(t, new(ChatLinkTestSuite))
}

type chatLinkFixture struct {
	ctx   context.Context
	fake  *chat.Fake
	facts repository.ChatFactRepository
	links repository.WalletLinkRepository
	pools *poolFixture
	link  *business.ChatLink
}

const roomID = "room-1"

func (s *ChatLinkTestSuite) fixture(t *testing.T, dep *definition.DependencyOption) *chatLinkFixture {
	ctx, svc := s.CreateService(t, dep)
	workMan, dbPool := s.GetRepoDeps(ctx, svc)
	pf := newPoolFixture(t, ctx, dbPool, workMan)
	pf.head.block = 20
	pf.seedPool(t, 5)
	fake := chat.NewFake()
	facts := repository.NewChatFactRepository(ctx, dbPool, workMan)
	link := business.NewChatLink(business.ChatLinkDeps{
		Facts: facts, Pools: pf.repos.Pools, PoolService: pf.svc, Poster: fake,
	})
	return &chatLinkFixture{ctx: ctx, fake: fake, facts: facts, links: pf.repos.Links, pools: pf, link: link}
}

func memberFact(eventID, groupID, action string, targets ...string) business.RoomEventFact {
	return business.RoomEventFact{
		EventID: eventID, RoomID: roomID, GroupID: groupID, SubscriptionID: "sub-owner", ProfileID: "owner",
		RoomEventType: "ROOM_EVENT_TYPE_ROOM_CHANGE", PayloadType: "PAYLOAD_TYPE_ROOM_CHANGE",
		SentAt: time.Now().UTC().Format(time.RFC3339Nano),
		RoomChange: &business.RoomChangeFact{Action: action, ActorSubscriptionID: "sub-owner",
			TargetSubscriptionIDs: targets},
	}
}

func (s *ChatLinkTestSuite) TestChatLink_MemberAddedPostsJoinPrompt() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		linkedProfile, unlinkedProfile := util.IDString(), util.IDString()
		_, err := f.links.Link(f.ctx, linkedProfile, memberAddr.Hex())
		require.NoError(t, err)
		f.fake.SetProfiles(roomID, map[string]string{"sub-a": linkedProfile, "sub-b": unlinkedProfile})

		err = f.link.Handle(f.ctx, memberFact("ev-1", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "sub-a", "sub-b"))
		require.NoError(t, err)

		posts := f.fake.Posts()
		require.Len(t, posts, 2, "one prompt per added member")
		for _, p := range posts {
			require.Equal(t, roomID, p.RoomID)
			require.Equal(t, chat.KindPoolJoinPrompt, p.Card.Kind)
			require.Equal(t, poolAddr.Hex(), p.Card.Fields["pool"])
			require.Equal(t, "/v1/pools/"+poolAddr.Hex()+"/prepare-deposit", p.Card.Fields["deposit_path"])
			require.Equal(t, "", p.Card.Fields["suggested_assets"], "the app fills the default commitment")
			require.Equal(t, "S/USDC", p.Card.Fields["market_symbol"])
			require.Contains(t, p.Card.Fields, "nav_per_share")
			require.Contains(t, p.Card.Fields, "member_count")
		}
		for _, p := range posts {
			require.NotContains(t, p.Card.Fields, "wallet_linked", "a room card never reveals a member's wallet state")
		}

		body, err := posts[0].Card.Body()
		require.NoError(t, err)
		require.Contains(t, string(body), `"socialtrader":{`)
		require.Contains(t, string(body), `"kind":"pool_join_prompt"`)
		require.Contains(t, string(body), `"v":1`)

		fact, err := f.facts.GetByEventID(f.ctx, "ev-1")
		require.NoError(t, err)
		require.True(t, fact.Handled)
	})
}

func (s *ChatLinkTestSuite) TestChatLink_MemberAddedCardIsNeutralToHoldings() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		holder, stranger := util.IDString(), util.IDString()
		_, err := f.links.Link(f.ctx, holder, memberAddr.Hex())
		require.NoError(t, err)
		require.NoError(t, f.pools.repos.Memberships.Upsert(f.ctx, &models.PoolMembership{PoolAddress: poolAddr.Hex(),
			Wallet: memberAddr.Hex(), Shares: "10", QueuedShares: "0", CostBasisQuote: "10", LastBlock: 5}))
		f.fake.SetProfiles(roomID, map[string]string{"sub-holder": holder, "sub-stranger": stranger})

		require.NoError(t, f.link.Handle(f.ctx, memberFact("ev-2", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED",
			"sub-holder", "sub-stranger")))
		posts := f.fake.Posts()
		require.Len(t, posts, 2, "the same prompt is posted for every added member, whatever they hold")
		require.Equal(t, posts[0].Card, posts[1].Card, "card presence or content never reveals holdings")
		require.Empty(t, f.fake.ResolveCalls(), "no per-member lookup is needed for a neutral card")
	})
}

func (s *ChatLinkTestSuite) TestChatLink_DuplicateFactPostsOnce() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		f.fake.SetProfiles(roomID, map[string]string{"sub-a": util.IDString()})
		fact := memberFact("ev-dup", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "sub-a")

		require.NoError(t, f.link.Handle(f.ctx, fact))
		require.NoError(t, f.link.Handle(f.ctx, fact))
		require.NoError(t, f.link.Handle(f.ctx, fact))
		require.Len(t, f.fake.Posts(), 1, "a replayed fact posts exactly one card")
	})
}

func (s *ChatLinkTestSuite) TestChatLink_UnknownPoolIsDropped() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		fact := memberFact("ev-unknown", "0x0000000000000000000000000000000000000bad", "ROOM_CHANGE_ACTION_MEMBER_ADDED", "sub-a")

		require.NoError(t, f.link.Handle(f.ctx, fact), "an unknown pool is acked, never retried forever")
		require.Empty(t, f.fake.Posts())
		require.Empty(t, f.fake.ResolveCalls(), "nothing is looked up for a room that is not a pool")
		stored, err := f.facts.GetByEventID(f.ctx, "ev-unknown")
		require.NoError(t, err)
		require.True(t, stored.Handled)
		require.Contains(t, stored.LastError, "unknown pool")

		// Facts without a room change are dropped the same way.
		plain := memberFact("ev-text", poolAddr.Hex(), "", "")
		plain.RoomChange = nil
		plain.PayloadType = "PAYLOAD_TYPE_TEXT"
		require.NoError(t, f.link.Handle(f.ctx, plain))
		require.Empty(t, f.fake.Posts())

		// A fact without an event id is refused (the queue handler skips it first).
		require.ErrorIs(t, f.link.Handle(f.ctx, business.RoomEventFact{RoomID: roomID}), business.ErrValidation)
	})
}

func (s *ChatLinkTestSuite) TestChatLink_MemberRemovedCardIsNeutralToHoldings() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		holder, empty := util.IDString(), util.IDString()
		_, err := f.links.Link(f.ctx, holder, memberAddr.Hex())
		require.NoError(t, err)
		_, err = f.links.Link(f.ctx, empty, leaderAddr.Hex())
		require.NoError(t, err)
		require.NoError(t, f.pools.repos.Memberships.Upsert(f.ctx, &models.PoolMembership{PoolAddress: poolAddr.Hex(),
			Wallet: memberAddr.Hex(), Shares: "500000", QueuedShares: "0", CostBasisQuote: "500000", LastBlock: 5}))
		f.fake.SetProfiles(roomID, map[string]string{"sub-holder": holder, "sub-empty": empty, "sub-nolink": util.IDString()})

		fact := memberFact("ev-rm", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_REMOVED", "sub-holder", "sub-empty", "sub-nolink")
		require.NoError(t, f.link.Handle(f.ctx, fact))

		posts := f.fake.Posts()
		require.Len(t, posts, 3, "every removed member gets the same leave prompt, whatever they hold")
		for _, p := range posts {
			require.Equal(t, chat.KindPoolLeavePrompt, p.Card.Kind)
			require.Equal(t, "/v1/pools/"+poolAddr.Hex()+"/prepare-redeem", p.Card.Fields["redeem_path"])
			require.Equal(t, roomID, p.Card.Fields["room_ref"])
			require.NotContains(t, p.Card.Fields, "shares", "holdings are never posted into the room")
			require.NotContains(t, p.Card.Fields, "value_quote")
		}
		require.Equal(t, posts[0].Card, posts[2].Card)
	})
}

func (s *ChatLinkTestSuite) TestChatLink_RoleChangedPostsNotice() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		f.fake.SetProfiles(roomID, map[string]string{"sub-a": util.IDString()})
		require.NoError(t, f.link.Handle(f.ctx, memberFact("ev-role", "room-1", "ROOM_CHANGE_ACTION_ROLE_CHANGED", "sub-a")))
		posts := f.fake.Posts()
		require.Len(t, posts, 1)
		require.Equal(t, chat.KindPoolNotice, posts[0].Card.Kind)
		require.Equal(t, poolAddr.Hex(), posts[0].Card.Fields["pool"], "group_id may be the room ref too")
	})
}

func (s *ChatLinkTestSuite) TestChatLink_TransportErrorIsReturned() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		f.fake.SetProfiles(roomID, map[string]string{"sub-a": util.IDString()})
		f.fake.FailPosts(errors.New("chat unavailable"))
		fact := memberFact("ev-tx", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "sub-a")

		err := f.link.Handle(f.ctx, fact)
		require.Error(t, err, "a transport failure is returned so the queue redelivers")
		stored, err := f.facts.GetByEventID(f.ctx, "ev-tx")
		require.NoError(t, err)
		require.False(t, stored.Handled)

		// Redelivery after chat recovers posts the card exactly once.
		f.fake.FailPosts(nil)
		require.NoError(t, f.link.Handle(f.ctx, fact))
		require.Len(t, f.fake.Posts(), 1)
		require.NoError(t, f.link.Handle(f.ctx, fact))
		require.Len(t, f.fake.Posts(), 1)
	})
}

func (s *ChatLinkTestSuite) TestChatLink_DropsFactFromUnboundRoom() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		f.fake.SetProfiles("room-other", map[string]string{"sub-a": util.IDString()})
		fact := memberFact("ev-unbound", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "sub-a")
		fact.RoomID = "room-other"

		require.NoError(t, f.link.Handle(f.ctx, fact))
		require.Empty(t, f.fake.Posts(), "a fact from a room that is not the pool's room posts nothing")
		stored, err := f.facts.GetByEventID(f.ctx, "ev-unbound")
		require.NoError(t, err)
		require.True(t, stored.Handled)
		require.Contains(t, stored.LastError, "unbound room")

		// Cards always go to the pool's own room, whatever the fact says.
		f.fake.SetProfiles(roomID, map[string]string{"sub-b": util.IDString()})
		ok := memberFact("ev-bound", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "sub-b")
		ok.RoomID = "ROOM-1"
		require.NoError(t, f.link.Handle(f.ctx, ok))
		require.Len(t, f.fake.Posts(), 1)
		require.Equal(t, roomID, f.fake.Posts()[0].RoomID)
	})
}

func (s *ChatLinkTestSuite) TestChatLink_SkipsUnverifiedPool() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep)
		require.NoError(t, f.pools.repos.Pools.SetRoomVerified(f.ctx, poolAddr.Hex(), false))
		f.fake.SetProfiles(roomID, map[string]string{"sub-a": util.IDString()})

		require.NoError(t, f.link.Handle(f.ctx, memberFact("ev-unv", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "sub-a")))
		require.Empty(t, f.fake.Posts(), "an unverified room binding gets no cards")
		stored, err := f.facts.GetByEventID(f.ctx, "ev-unv")
		require.NoError(t, err)
		require.True(t, stored.Handled)
	})
}
