package business_test

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/tests"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// fakeCreator records createPool calls and answers with a fixed pool.
type fakeCreator struct {
	mu    sync.Mutex
	calls []chain.CreatePoolParams
	pool  common.Address
	err   error
	delay time.Duration
}

func (f *fakeCreator) CreatePool(_ context.Context, p chain.CreatePoolParams) (chain.CreatePoolResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, p)
	err, pool, delay := f.err, f.pool, f.delay
	f.mu.Unlock()
	time.Sleep(delay)
	if err != nil {
		return chain.CreatePoolResult{}, err
	}
	return chain.CreatePoolResult{Pool: pool, TxHash: common.HexToHash("0xabc"), Block: 42}, nil
}

func (f *fakeCreator) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type PoolCreateTestSuite struct {
	tests.BaseTestSuite
}

func TestPoolCreateTestSuite(t *testing.T) {
	suite.Run(t, new(PoolCreateTestSuite))
}

func (s *PoolCreateTestSuite) TestCreatePool() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		ps := newPoolFixture(t, ctx, dbPool, workMan)
		creator := &fakeCreator{pool: poolAddr}
		ps.svc.SetCreator(creator)
		chatFake := chat.NewFake()
		ps.svc.SetChat(chatFake)
		market := sUSDC()
		market.MarketID = marketHash.Hex()

		leaderProfile := util.IDString()
		req := business.CreatePoolRequest{RoomRef: "room-1", MarketID: "S_USDC", PerformanceFeeBps: 1000,
			MinLeaderSkinBps: 500, MaxTvlQuote: "100000000000"}

		// Not authenticated.
		_, err := ps.svc.CreatePool(ctx, "", req)
		require.ErrorIs(t, err, business.ErrUnauthenticated)

		// Authenticated but no wallet linked: the leader must be a wallet.
		_, err = ps.svc.CreatePool(ctx, leaderProfile, req)
		require.ErrorIs(t, err, business.ErrFailedPrecondition)
		require.Empty(t, creator.calls)

		_, err = ps.repos.Links.Link(ctx, leaderProfile, leaderAddr.Hex())
		require.NoError(t, err)
		chatFake.SetRoles("room-1", leaderProfile, []string{"owner"})
		chatFake.SetRoles("room-2", leaderProfile, []string{"admin", "member"})

		// Fee above the contract's cap is refused before anything is sent.
		tooHigh := req
		tooHigh.PerformanceFeeBps = 2001
		_, err = ps.svc.CreatePool(ctx, leaderProfile, tooHigh)
		require.ErrorIs(t, err, business.ErrValidation)
		require.Empty(t, creator.calls)

		badSkin := req
		badSkin.MinLeaderSkinBps = 10_001
		_, err = ps.svc.CreatePool(ctx, leaderProfile, badSkin)
		require.ErrorIs(t, err, business.ErrValidation)

		unknownMarket := req
		unknownMarket.MarketID = "NOPE"
		_, err = ps.svc.CreatePool(ctx, leaderProfile, unknownMarket)
		require.ErrorIs(t, err, business.ErrNotFound)
		require.Empty(t, creator.calls)

		// Happy path: the leader is the caller's linked wallet.
		res, err := ps.svc.CreatePool(ctx, leaderProfile, req)
		require.NoError(t, err)
		require.Equal(t, poolAddr.Hex(), res.Pool)
		require.Equal(t, common.HexToHash("0xabc").Hex(), res.TxHash)
		require.Len(t, creator.calls, 1)
		call := creator.calls[0]
		require.Equal(t, leaderAddr, call.Leader)
		require.Equal(t, marketHash, common.Hash(call.MarketID))
		require.Equal(t, uint16(1000), call.PerformanceFeeBps)
		require.Equal(t, uint16(500), call.MinLeaderSkinBps)
		require.Equal(t, 0, big.NewInt(100_000_000_000).Cmp(call.MaxTvlQuote))
		require.Equal(t, "room-1", call.RoomRef)

		// The pool is known immediately, before the indexer catches up.
		pool, err := ps.repos.Pools.GetByRoomRef(ctx, "room-1")
		require.NoError(t, err)
		require.Equal(t, leaderAddr.Hex(), common.HexToAddress(pool.Leader).Hex())
		require.Equal(t, uint64(42), pool.CreatedBlock)
		require.True(t, pool.RoomVerified, "a pool created through the service has a verified room binding")

		// A room has one pool.
		_, err = ps.svc.CreatePool(ctx, leaderProfile, req)
		require.ErrorIs(t, err, business.ErrAlreadyExists)
		require.Len(t, creator.calls, 1)

		// By bytes32 market id too.
		byHash := req
		byHash.RoomRef, byHash.MarketID = "room-2", marketHash.Hex()
		_, err = ps.svc.CreatePool(ctx, leaderProfile, byHash)
		require.NoError(t, err)
		require.Len(t, creator.calls, 2)
	})
}

func (s *PoolCreateTestSuite) TestPools_CreatePoolRequiresRoomOwnerOrAdmin() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		ps := newPoolFixture(t, ctx, dbPool, workMan)
		creator := &fakeCreator{pool: poolAddr}
		ps.svc.SetCreator(creator)
		chatFake := chat.NewFake()
		ps.svc.SetChat(chatFake)
		profile := util.IDString()
		_, err := ps.repos.Links.Link(ctx, profile, leaderAddr.Hex())
		require.NoError(t, err)
		req := business.CreatePoolRequest{RoomRef: "room-9", MarketID: "S_USDC"}

		// Not in the room at all.
		_, err = ps.svc.CreatePool(ctx, profile, req)
		require.ErrorIs(t, err, business.ErrPermissionDenied)
		// A plain member.
		chatFake.SetRoles("room-9", profile, []string{"member"})
		_, err = ps.svc.CreatePool(ctx, profile, req)
		require.ErrorIs(t, err, business.ErrPermissionDenied)
		require.Empty(t, creator.calls, "nothing is sent for a caller who does not run the room")

		chatFake.SetRoles("room-9", profile, []string{"admin"})
		_, err = ps.svc.CreatePool(ctx, profile, req)
		require.NoError(t, err)
		require.Len(t, creator.calls, 1)

		// Without chat the binding cannot be verified at all.
		ps.svc.SetChat(nil)
		_, err = ps.svc.CreatePool(ctx, profile, business.CreatePoolRequest{RoomRef: "room-10", MarketID: "S_USDC"})
		require.ErrorIs(t, err, business.ErrFailedPrecondition)
	})
}

func (s *PoolCreateTestSuite) TestPools_CreatePoolRejectsNonCanonicalRoomRef() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		ps := newPoolFixture(t, ctx, dbPool, workMan)
		creator := &fakeCreator{pool: poolAddr}
		ps.svc.SetCreator(creator)
		chatFake := chat.NewFake()
		ps.svc.SetChat(chatFake)
		profile := util.IDString()
		_, err := ps.repos.Links.Link(ctx, profile, leaderAddr.Hex())
		require.NoError(t, err)
		chatFake.SetRoles("room-abc", profile, []string{"owner"})

		for _, bad := range []string{"Room-ABC", "ab", "room abc", "room/abc", "room.abc", "x" + strings.Repeat("y", 40)} {
			_, err = ps.svc.CreatePool(ctx, profile, business.CreatePoolRequest{RoomRef: bad, MarketID: "S_USDC"})
			require.ErrorIs(t, err, business.ErrValidation, "room_ref %q must match [0-9a-z_-]{3,40}", bad)
		}
		require.Empty(t, creator.calls)

		// Surrounding whitespace is trimmed; the one canonical value is used
		// for verification, the transaction and the stored row.
		res, err := ps.svc.CreatePool(ctx, profile, business.CreatePoolRequest{RoomRef: "  room-abc\n", MarketID: "S_USDC"})
		require.NoError(t, err)
		require.Equal(t, "room-abc", creator.calls[0].RoomRef)
		pool, err := ps.repos.Pools.GetByAddress(ctx, res.Pool)
		require.NoError(t, err)
		require.Equal(t, "room-abc", pool.RoomRef)
	})
}

func (s *PoolCreateTestSuite) TestPools_CreatePoolDuplicateRoomRefRefused() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		ps := newPoolFixture(t, ctx, dbPool, workMan)
		creator := &fakeCreator{pool: poolAddr}
		ps.svc.SetCreator(creator)
		chatFake := chat.NewFake()
		ps.svc.SetChat(chatFake)
		profile := util.IDString()
		_, err := ps.repos.Links.Link(ctx, profile, leaderAddr.Hex())
		require.NoError(t, err)
		chatFake.SetRoles("room-dup", profile, []string{"owner"})

		_, err = ps.svc.CreatePool(ctx, profile, business.CreatePoolRequest{RoomRef: "room-dup", MarketID: "S_USDC"})
		require.NoError(t, err)
		creator.pool = pool2Addr
		_, err = ps.svc.CreatePool(ctx, profile, business.CreatePoolRequest{RoomRef: " room-dup ", MarketID: "S_USDC"})
		require.ErrorIs(t, err, business.ErrAlreadyExists, "a room has one pool, however the ref is spelled")
		require.Len(t, creator.calls, 1)

		// The database refuses a second pool for the room even if a writer
		// bypassed the service's check.
		err = ps.repos.Pools.Upsert(ctx, &models.Pool{Address: pool2Addr.Hex(), MarketID: marketHash.Hex(),
			Leader: leaderAddr.Hex(), RoomRef: "room-dup", CreatedBlock: 50})
		require.Error(t, err, "pools.room_ref is unique")

		// Pools discovered without a room reference do not collide.
		for _, addr := range []string{"0x0000000000000000000000000000000000000101", "0x0000000000000000000000000000000000000102"} {
			require.NoError(t, ps.repos.Pools.Upsert(ctx, &models.Pool{Address: addr, MarketID: marketHash.Hex(),
				Leader: leaderAddr.Hex(), CreatedBlock: 51}))
		}
	})
}

func (s *PoolCreateTestSuite) TestPools_CreatePoolReservesRoomAtomically() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		ps := newPoolFixture(t, ctx, dbPool, workMan)
		creator := &fakeCreator{pool: poolAddr, delay: 300 * time.Millisecond}
		ps.svc.SetCreator(creator)
		chatFake := chat.NewFake()
		ps.svc.SetChat(chatFake)
		profile := util.IDString()
		_, err := ps.repos.Links.Link(ctx, profile, leaderAddr.Hex())
		require.NoError(t, err)
		chatFake.SetRoles("room-race", profile, []string{"owner"})
		req := business.CreatePoolRequest{RoomRef: "room-race", MarketID: "S_USDC"}

		// Two concurrent requests for one room: the reservation is taken
		// inside the database before anything is sent, so exactly one
		// transaction goes out and the other caller is told the room is taken.
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = ps.svc.CreatePool(ctx, profile, req)
			}()
		}
		wg.Wait()
		succeeded, taken := 0, 0
		for _, e := range errs {
			switch {
			case e == nil:
				succeeded++
			case errors.Is(e, business.ErrAlreadyExists):
				taken++
			default:
				t.Fatalf("unexpected error: %v", e)
			}
		}
		require.Equal(t, 1, succeeded)
		require.Equal(t, 1, taken)
		require.Equal(t, 1, creator.callCount(), "only the reservation holder sends createPool")

		// The reservation is released after success (the pool row now holds
		// the room) and after a failed send, so a retry can proceed.
		held, err := ps.repos.Reservations.Reserve(ctx, "room-race", util.IDString(), time.Minute)
		require.NoError(t, err)
		require.True(t, held, "no stale reservation lingers after the pool exists")
		require.NoError(t, ps.repos.Reservations.Release(ctx, "room-race"))

		failing := &fakeCreator{err: errors.New("node down")}
		ps.svc.SetCreator(failing)
		chatFake.SetRoles("room-fail", profile, []string{"owner"})
		_, err = ps.svc.CreatePool(ctx, profile, business.CreatePoolRequest{RoomRef: "room-fail", MarketID: "S_USDC"})
		require.ErrorIs(t, err, business.ErrChainUnavailable)
		held, err = ps.repos.Reservations.Reserve(ctx, "room-fail", util.IDString(), time.Minute)
		require.NoError(t, err)
		require.True(t, held, "a failed send releases the room")
	})
}

func (s *PoolCreateTestSuite) TestCreatePool_DisabledWithoutKey() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		ps := newPoolFixture(t, ctx, dbPool, workMan)
		_, err := ps.repos.Links.Link(ctx, "profile-1", leaderAddr.Hex())
		require.NoError(t, err)
		_, err = ps.svc.CreatePool(ctx, "profile-1", business.CreatePoolRequest{RoomRef: "r", MarketID: "S_USDC"})
		require.ErrorIs(t, err, business.ErrFailedPrecondition, "no creator key means the RPC is disabled")
	})
}

var _ = models.Pool{}
