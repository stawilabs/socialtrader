package business_test

import (
	"context"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/workerpool"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

func navs(perShare ...string) []*models.NavSnapshot {
	out := make([]*models.NavSnapshot, 0, len(perShare))
	for i, p := range perShare {
		out = append(out, &models.NavSnapshot{Block: uint64(i + 1), NavPerShare: p, Nav: p, TotalShares: "1"})
	}
	return out
}

func TestPools_PerformanceReturnAndDrawdown(t *testing.T) {
	tests := []struct {
		name         string
		series       []*models.NavSnapshot
		wantReturn   string
		wantDrawdown string
	}{
		{"up, dip, recover", navs("1000000000000000000", "1200000000000000000", "900000000000000000",
			"1100000000000000000"), "1000", "2500"},
		{"monotonic up", navs("1000", "1100", "1210"), "2100", "0"},
		{"straight loss", navs("1000", "500"), "-5000", "5000"},
		{"single point", navs("1000"), "0", "0"},
		{"empty", nil, "0", "0"},
		{"zero start", navs("0", "100"), "0", "0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ret, dd := business.ComputePerformance(tc.series)
			require.Equal(t, tc.wantReturn, ret)
			require.Equal(t, tc.wantDrawdown, dd)
		})
	}
}

type PoolServiceTestSuite struct {
	tests.BaseTestSuite
}

func TestPoolServiceTestSuite(t *testing.T) {
	suite.Run(t, new(PoolServiceTestSuite))
}

type poolFixture struct {
	ctx   context.Context
	repos business.PoolRepos
	head  *fakeBook
	svc   *business.PoolService
	chain *fakeChain
}

func (s *PoolServiceTestSuite) fixture(t *testing.T, dep *definition.DependencyOption, head uint64) *poolFixture {
	ctx, svc := s.CreateService(t, dep)
	workMan, dbPool := s.GetRepoDeps(ctx, svc)
	f := newPoolFixture(t, ctx, dbPool, workMan)
	f.head.block = head
	return f
}

// newPoolFixture builds the pool service over an existing service's pool.
func newPoolFixture(
	t *testing.T, ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager,
) *poolFixture {
	t.Helper()
	repos := business.PoolRepos{
		Pools:        repository.NewPoolRepository(ctx, dbPool, workMan),
		Memberships:  repository.NewPoolMembershipRepository(ctx, dbPool, workMan),
		Navs:         repository.NewNavSnapshotRepository(ctx, dbPool, workMan),
		Links:        repository.NewWalletLinkRepository(ctx, dbPool, workMan),
		Reservations: repository.NewRoomReservationRepository(ctx, dbPool, workMan),
	}
	preparer, err := chain.NewPreparer(testAddrs())
	require.NoError(t, err)
	hs := &fakeBook{}
	fc := newFakeChain(20)
	fc.pools[poolAddr] = &poolState{
		nav: big.NewInt(2_000_000), navPerShare: big.NewInt(1_000_000_000_000_000_000),
		totalShares: big.NewInt(2_000_000), maxTvl: big.NewInt(1_000_000), leader: leaderAddr,
		feeBps: 1000, skinBps: 500, marketID: marketHash,
		shares: map[common.Address]map[uint64]*big.Int{}, queued: map[common.Address]map[uint64]*big.Int{},
	}
	market := sUSDC()
	market.MarketID = marketHash.Hex()
	catalog := &fakeCatalog{markets: map[string]*models.Market{"S_USDC": market}}
	svc := business.NewPoolService(repos, catalog, preparer, hs, 10)
	svc.SetPoolReader(chain.NewPoolReader(fc))
	fc.addToken(common.HexToAddress(usdcAddr))
	svc.SetERC20Reader(chain.NewERC20Reader(fc))
	return &poolFixture{ctx: ctx, repos: repos, head: hs, svc: svc, chain: fc}
}

func (f *poolFixture) seedPool(t *testing.T, navBlocks ...uint64) *models.Pool {
	t.Helper()
	pool := &models.Pool{Address: poolAddr.Hex(), MarketID: marketHash.Hex(), Leader: leaderAddr.Hex(), RoomRef: "room-1",
		PerformanceFeeBps: 1000, MinLeaderSkinBps: 500, MaxTvlQuote: "1000000", CreatedBlock: 1, RoomVerified: true}
	require.NoError(t, f.repos.Pools.Upsert(f.ctx, pool))
	for i, b := range navBlocks {
		_, err := f.repos.Navs.InsertIfNew(f.ctx, &models.NavSnapshot{PoolAddress: poolAddr.Hex(), Block: b,
			BlockHash: "0xh", NavPerShare: big.NewInt(int64(1_000_000_000_000_000_000 + i*100_000_000_000_000_000)).String(),
			Nav: "2000000", TotalShares: "2000000", At: time.Now()})
		require.NoError(t, err)
	}
	return pool
}

func (s *PoolServiceTestSuite) TestPools_TierFinalizedOnlyBehindReorgDepth() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedPool(t, 5)

		view, err := f.svc.Get(f.ctx, poolAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, business.TierFinalized, view.Tier, "block 5 is 15 behind head 20")
		require.Equal(t, uint64(5), view.Nav.Block)
		require.Equal(t, uint64(20), view.Head)

		_, err = f.repos.Navs.InsertIfNew(f.ctx, &models.NavSnapshot{PoolAddress: poolAddr.Hex(), Block: 15,
			BlockHash: "0xh", NavPerShare: "1", Nav: "1", TotalShares: "1", At: time.Now()})
		require.NoError(t, err)
		view, err = f.svc.Get(f.ctx, "room-1")
		require.NoError(t, err)
		require.Equal(t, business.TierIndexed, view.Tier, "block 15 is only 5 behind head 20")

		perf, err := f.svc.Performance(f.ctx, poolAddr.Hex(), 0, 100)
		require.NoError(t, err)
		require.Len(t, perf.Series, 2)
		require.Equal(t, business.TierIndexed, perf.Tier)
		require.Equal(t, "pool-nav-v1", perf.FormulaVersion)
		require.Equal(t, uint64(15), perf.AsOfBlock)

		_, err = f.svc.Get(f.ctx, "0x0000000000000000000000000000000000000001")
		require.ErrorIs(t, err, business.ErrNotFound)
	})
}

func (s *PoolServiceTestSuite) TestPools_PerformanceUsesLatestSnapshotsBeyondLimit() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 100)
		// Ten snapshots, NAV per share rising with the block; a limit of 3 must
		// return the three latest (not the three oldest) so return and as-of
		// describe the present.
		f.seedPool(t, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10)
		perf, err := f.svc.Performance(f.ctx, poolAddr.Hex(), 0, 3)
		require.NoError(t, err)
		require.Len(t, perf.Series, 3)
		require.Equal(t, uint64(8), perf.Series[0].Block, "ascending order within the latest window")
		require.Equal(t, uint64(10), perf.Series[2].Block)
		require.Equal(t, uint64(10), perf.AsOfBlock, "as-of is the latest snapshot")
		// 1.7 -> 1.9 per share within the window.
		require.Equal(t, "1176", perf.ReturnBps)

		// from_block narrows the window from below without changing the latest end.
		perf, err = f.svc.Performance(f.ctx, poolAddr.Hex(), 9, 100)
		require.NoError(t, err)
		require.Len(t, perf.Series, 2)
		require.Equal(t, uint64(10), perf.AsOfBlock)
	})
}

func (s *PoolServiceTestSuite) TestPools_ListAndMembership() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedPool(t, 5)
		require.NoError(t, f.repos.Memberships.Upsert(f.ctx, &models.PoolMembership{PoolAddress: poolAddr.Hex(),
			Wallet: memberAddr.Hex(), Shares: "500000", QueuedShares: "1000", CostBasisQuote: "500000", LastBlock: 5}))

		list, err := f.svc.List(f.ctx)
		require.NoError(t, err)
		require.Len(t, list, 1)
		require.Equal(t, int64(1), list[0].MemberCount)

		m, err := f.svc.Membership(f.ctx, poolAddr.Hex(), memberAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "500000", m.Shares)
		require.Equal(t, "2500", m.ShareBps, "500000 of 2000000 shares")
		require.Equal(t, "500000", m.ValueQuote, "shares * nav / totalShares")
		require.Equal(t, "1000", m.QueuedShares)

		require.Equal(t, "500000", m.PreviewAssets, "previewRedeem of the full balance (fake: 1:1)")
		require.Equal(t, "5000", m.PreviewFee, "fake fee: 1%")

		none, err := f.svc.Membership(f.ctx, poolAddr.Hex(), leaderAddr.Hex())
		require.NoError(t, err)
		require.Equal(t, "0", none.Shares, "a wallet without shares is an empty membership")
		require.Empty(t, none.PreviewAssets, "no preview without shares")
		require.Empty(t, none.PreviewFee)

		_, err = f.svc.Membership(f.ctx, poolAddr.Hex(), "nope")
		require.ErrorIs(t, err, business.ErrValidation)
	})
}

func (s *PoolServiceTestSuite) TestPools_PrepareDepositBuildsCalldata() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedPool(t, 5)

		tx, err := f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "1000000", memberAddr.Hex(), "999000", nil, "")
		require.NoError(t, err)
		want, err := chain.StrategyPoolABI().Pack("deposit", big.NewInt(1000000), memberAddr, big.NewInt(999000))
		require.NoError(t, err)
		require.Equal(t, poolAddr.Hex(), tx.To)
		require.Equal(t, "0x"+common.Bytes2Hex(want), tx.Data)

		_, err = f.svc.PrepareDeposit(f.ctx, "0x0000000000000000000000000000000000000001", "1", memberAddr.Hex(), "0", nil, "")
		require.ErrorIs(t, err, business.ErrNotFound, "deposits are prepared only for known pools")

		_, err = f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "x", memberAddr.Hex(), "0", nil, "")
		require.ErrorIs(t, err, business.ErrValidation)

		redeem, err := f.svc.PrepareRedeem(f.ctx, poolAddr.Hex(), "5", memberAddr.Hex(), "4")
		require.NoError(t, err)
		require.Equal(t, poolAddr.Hex(), redeem.To)
		wantRedeem, err := chain.StrategyPoolABI().Pack("redeem", big.NewInt(5), memberAddr, big.NewInt(4))
		require.NoError(t, err)
		require.Equal(t, "0x"+common.Bytes2Hex(wantRedeem), redeem.Data)
	})
}

func (s *PoolServiceTestSuite) TestPools_PrepareLeaderOrderChecksLinkedWallet() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedPool(t, 5)
		args := chain.LeaderOrderArgs{IsBid: true, Price: "2000000", BaseAmount: "1000"}

		// Anonymous: allowed, the contract enforces onlyLeader.
		tx, err := f.svc.PrepareLeaderOrder(f.ctx, poolAddr.Hex(), chain.LeaderOrderLimit, args)
		require.NoError(t, err)
		require.Equal(t, poolAddr.Hex(), tx.To)

		leaderProfile, memberProfile := util.IDString(), util.IDString()
		_, err = f.repos.Links.Link(f.ctx, leaderProfile, leaderAddr.Hex())
		require.NoError(t, err)
		_, err = f.repos.Links.Link(f.ctx, memberProfile, memberAddr.Hex())
		require.NoError(t, err)

		asLeader := authCtx(f.ctx, leaderProfile)
		_, err = f.svc.PrepareLeaderOrder(asLeader, poolAddr.Hex(), chain.LeaderOrderLimit, args)
		require.NoError(t, err)

		asMember := authCtx(f.ctx, memberProfile)
		_, err = f.svc.PrepareLeaderOrder(asMember, poolAddr.Hex(), chain.LeaderOrderLimit, args)
		require.ErrorIs(t, err, business.ErrPermissionDenied)

		// Authenticated but no wallet linked: allowed, the chain decides.
		asUnlinked := authCtx(f.ctx, util.IDString())
		_, err = f.svc.PrepareLeaderOrder(asUnlinked, poolAddr.Hex(), chain.LeaderOrderLimit, args)
		require.NoError(t, err)

		// settleQueue, cancelForRedeems, crystallizeFee and claimToFree are
		// permissionless: a non-leader may prepare them.
		tx, err = f.svc.PrepareLeaderOrder(asMember, poolAddr.Hex(), chain.LeaderOrderSettleQueue,
			chain.LeaderOrderArgs{MaxLevels: 4})
		require.NoError(t, err)
		want, err := chain.StrategyPoolABI().Pack("settleQueue", big.NewInt(4))
		require.NoError(t, err)
		require.Equal(t, "0x"+common.Bytes2Hex(want), tx.Data)
		for _, kind := range []chain.LeaderOrderKind{chain.LeaderOrderCancelForRedeems, chain.LeaderOrderCrystallizeFee,
			chain.LeaderOrderClaim} {
			_, err = f.svc.PrepareLeaderOrder(asMember, poolAddr.Hex(), kind,
				chain.LeaderOrderArgs{OrderID: 1, Token: usdcAddr, BaseAmount: "1"})
			require.NoError(t, err, string(kind))
		}
	})
}

func authCtx(ctx context.Context, profileID string) context.Context {
	claims := &security.AuthenticationClaims{}
	claims.Subject = profileID
	return claims.ClaimsToContext(ctx)
}

func (s *PoolServiceTestSuite) TestPools_PrepareDepositApprovalTargetsTheQuoteToken() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedPool(t, 5)

		tx, err := f.svc.PrepareDepositApproval(f.ctx, "room-1", "1000000")
		require.NoError(t, err)
		want, err := chain.ERC20ABI().Pack("approve", poolAddr, big.NewInt(1000000))
		require.NoError(t, err)
		require.Equal(t, usdcAddr, tx.To, "the approval is sent to the market's quote token")
		require.Equal(t, "0x"+common.Bytes2Hex(want), tx.Data, "and lets the pool pull exactly the committed amount")
		require.Contains(t, tx.Description, "room-1")

		_, err = f.svc.PrepareDepositApproval(f.ctx, "0x0000000000000000000000000000000000000001", "1")
		require.ErrorIs(t, err, business.ErrNotFound)
		_, err = f.svc.PrepareDepositApproval(f.ctx, "room-1", "ten")
		require.ErrorIs(t, err, business.ErrValidation)
	})
}

func (s *PoolServiceTestSuite) TestPools_PrepareDepositWithOwnerWaitsForTheAllowance() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.fixture(t, dep, 20)
		f.seedPool(t, 5)

		_, err := f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "1000000", memberAddr.Hex(), "0", nil, memberAddr.Hex())
		require.ErrorIs(t, err, business.ErrFailedPrecondition, "no allowance yet: the deposit would revert")
		require.ErrorContains(t, err, "allowance")

		f.chain.setAllowance(common.HexToAddress(usdcAddr), memberAddr, poolAddr, big.NewInt(999999))
		_, err = f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "1000000", memberAddr.Hex(), "0", nil, memberAddr.Hex())
		require.ErrorIs(t, err, business.ErrFailedPrecondition, "an allowance below the amount is not enough")

		f.chain.setAllowance(common.HexToAddress(usdcAddr), memberAddr, poolAddr, big.NewInt(1000000))
		tx, err := f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "1000000", memberAddr.Hex(), "0", nil, memberAddr.Hex())
		require.NoError(t, err, "the approval is mined: the deposit is prepared")
		require.Equal(t, poolAddr.Hex(), tx.To)

		// A permit carries its own approval, and callers that name no owner keep today's behaviour.
		permit := &chain.Permit{Deadline: "1", V: 27, R: "0x" + strings.Repeat("11", 32), S: "0x" + strings.Repeat("22", 32)}
		_, err = f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "5000000", leaderAddr.Hex(), "0", permit, leaderAddr.Hex())
		require.NoError(t, err)
		_, err = f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "5000000", leaderAddr.Hex(), "0", nil, "")
		require.NoError(t, err)

		_, err = f.svc.PrepareDeposit(f.ctx, poolAddr.Hex(), "1", memberAddr.Hex(), "0", nil, "someone")
		require.ErrorIs(t, err, business.ErrValidation, "owner must be an address")
	})
}
