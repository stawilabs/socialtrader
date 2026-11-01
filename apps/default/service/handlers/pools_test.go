package handlers_test

import (
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/handlers"
	"github.com/stawilabs/socialtrader/apps/default/service/models"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
	"github.com/stawilabs/socialtrader/pkg/chain"
	"github.com/stawilabs/socialtrader/pkg/connectserver"
)

const (
	poolAddr   = "0x5FbDB2315678afecb367f032d93F642f64180aa3"
	memberAddr = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	leaderAddr = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
)

type PoolsHandlerTestSuite struct {
	tests.BaseTestSuite
}

func TestPoolsHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(PoolsHandlerTestSuite))
}

func (s *PoolsHandlerTestSuite) TestPoolsHandler_GetMembership() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		repos := business.PoolRepos{
			Pools:       repository.NewPoolRepository(ctx, dbPool, workMan),
			Memberships: repository.NewPoolMembershipRepository(ctx, dbPool, workMan),
			Navs:        repository.NewNavSnapshotRepository(ctx, dbPool, workMan),
			Links:       repository.NewWalletLinkRepository(ctx, dbPool, workMan),
		}
		require.NoError(t, repos.Pools.Upsert(ctx, &models.Pool{Address: poolAddr, MarketID: "0xm", Leader: leaderAddr,
			RoomRef: "room-1", PerformanceFeeBps: 1000, MaxTvlQuote: "1", CreatedBlock: 1}))
		_, err := repos.Navs.InsertIfNew(ctx, &models.NavSnapshot{PoolAddress: poolAddr, Block: 5, BlockHash: "0xh",
			NavPerShare: "1000000000000000000", Nav: "4000000", TotalShares: "4000000", Mark: "1990000", At: time.Now()})
		require.NoError(t, err)
		require.NoError(t, repos.Memberships.Upsert(ctx, &models.PoolMembership{PoolAddress: poolAddr,
			Wallet: memberAddr, Shares: "1000000", QueuedShares: "0", CostBasisQuote: "1000000", LastBlock: 5}))

		preparer, err := chain.NewPreparer(testAddrs())
		require.NoError(t, err)
		catalog := &fakeCatalog{markets: map[string]*models.Market{"S_USDC": sUSDC()}}
		pools := business.NewPoolService(repos, catalog, preparer, &fakeBook{block: 20}, 10)

		server := connect.NewServer(connectserver.ErrorInterceptor())
		socialtraderv1connect.RegisterPoolServiceHandler(server, handlers.NewPoolsServer(pools))
		mux := http.NewServeMux()
		connectserver.Mount(mux, server, connectserver.SocialTrader())
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		cli := socialtraderv1connect.NewPoolServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL)))

		res, err := cli.GetMembership(ctx, &socialtraderv1.GetMembershipRequest{Pool: poolAddr, Wallet: memberAddr})
		require.NoError(t, err)
		require.Equal(t, "1000000", res.GetMembership().GetShares())
		require.Equal(t, "2500", res.GetMembership().GetShareBps())
		require.Equal(t, "1000000", res.GetMembership().GetValueQuote())

		pool, err := cli.GetPool(ctx, &socialtraderv1.GetPoolRequest{Pool: "room-1"})
		require.NoError(t, err)
		require.Equal(t, poolAddr, pool.GetPool().GetAddress())
		require.Equal(t, uint32(1), pool.GetPool().GetMemberCount())
		require.Equal(t, "finalized", pool.GetPool().GetTier())
		require.Equal(t, uint64(5), pool.GetPool().GetAsOfBlock())
		require.Equal(t, "1990000", pool.GetPool().GetMark())

		list, err := cli.ListPools(ctx, &socialtraderv1.ListPoolsRequest{})
		require.NoError(t, err)
		require.Len(t, list.GetPools(), 1)

		perf, err := cli.GetPoolPerformance(ctx, &socialtraderv1.GetPoolPerformanceRequest{Pool: poolAddr})
		require.NoError(t, err)
		require.Len(t, perf.GetSeries(), 1)
		require.Equal(t, "pool-nav-v1", perf.GetFormulaVersion())

		prepared, err := cli.PreparePoolDeposit(ctx, &socialtraderv1.PreparePoolDepositRequest{Pool: poolAddr,
			Assets: "100", Receiver: memberAddr})
		require.NoError(t, err)
		require.Equal(t, poolAddr, prepared.GetTo())
		wantDeposit, err := chain.StrategyPoolABI().Pack("deposit", big.NewInt(100), common.HexToAddress(memberAddr), big.NewInt(0))
		require.NoError(t, err)
		require.Equal(t, "0x"+common.Bytes2Hex(wantDeposit), prepared.GetData(), "min_shares defaults to 0")
		floored, err := cli.PreparePoolDeposit(ctx, &socialtraderv1.PreparePoolDepositRequest{Pool: poolAddr,
			Assets: "100", Receiver: memberAddr, MinShares: "95"})
		require.NoError(t, err)
		wantFloored, err := chain.StrategyPoolABI().Pack("deposit", big.NewInt(100), common.HexToAddress(memberAddr), big.NewInt(95))
		require.NoError(t, err)
		require.Equal(t, "0x"+common.Bytes2Hex(wantFloored), floored.GetData())
		approval, err := cli.PreparePoolApproval(ctx, &socialtraderv1.PreparePoolApprovalRequest{Pool: poolAddr, Assets: "100"})
		require.NoError(t, err)
		require.Equal(t, usdcAddr, approval.GetTo(), "the approval goes to the quote token")
		wantApprove, err := chain.ERC20ABI().Pack("approve", common.HexToAddress(poolAddr), big.NewInt(100))
		require.NoError(t, err)
		require.Equal(t, "0x"+common.Bytes2Hex(wantApprove), approval.GetData())
		require.Equal(t, "Approve pool room-1 to pull 100 USDC", approval.GetDescription())
		_, err = cli.PreparePoolApproval(ctx, &socialtraderv1.PreparePoolApprovalRequest{Pool: poolAddr, Assets: "lots"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		_, err = cli.PreparePoolDeposit(ctx, &socialtraderv1.PreparePoolDepositRequest{Pool: poolAddr,
			Assets: "100", Receiver: memberAddr, Owner: "someone"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "owner must be an address")
		_, err = cli.PreparePoolDeposit(ctx, &socialtraderv1.PreparePoolDepositRequest{Pool: poolAddr,
			Assets: "100", Receiver: memberAddr, Owner: memberAddr})
		require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err), "the gate needs a chain; none is wired in this test")
		redeemed, err := cli.PreparePoolRedeem(ctx, &socialtraderv1.PreparePoolRedeemRequest{Pool: poolAddr,
			Shares: "10", Receiver: memberAddr, MinAssets: "9"})
		require.NoError(t, err)
		wantRedeem, err := chain.StrategyPoolABI().Pack("redeem", big.NewInt(10), common.HexToAddress(memberAddr), big.NewInt(9))
		require.NoError(t, err)
		require.Equal(t, "0x"+common.Bytes2Hex(wantRedeem), redeemed.GetData())
		for kind, method := range map[socialtraderv1.PrepareLeaderOrderRequest_Kind]string{
			socialtraderv1.PrepareLeaderOrderRequest_KIND_CANCEL_FOR_REDEEMS: "cancelForRedeems",
			socialtraderv1.PrepareLeaderOrderRequest_KIND_CRYSTALLIZE_FEE:    "crystallizeFee",
		} {
			tx, lerr := cli.PrepareLeaderOrder(ctx, &socialtraderv1.PrepareLeaderOrderRequest{Pool: poolAddr, Kind: kind, OrderId: 3})
			require.NoError(t, lerr, method)
			require.Equal(t, "0x"+common.Bytes2Hex(chain.StrategyPoolABI().Methods[method].ID), tx.GetData()[:10], method)
		}

		_, err = cli.GetMembership(ctx, &socialtraderv1.GetMembershipRequest{Pool: poolAddr, Wallet: "bad"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		_, err = cli.GetPool(ctx, &socialtraderv1.GetPoolRequest{Pool: "0x0000000000000000000000000000000000000009"})
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
		_, err = cli.PrepareLeaderOrder(ctx, &socialtraderv1.PrepareLeaderOrderRequest{Pool: poolAddr,
			Kind: socialtraderv1.PrepareLeaderOrderRequest_KIND_UNSPECIFIED})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

		settle, err := cli.PrepareLeaderOrder(ctx, &socialtraderv1.PrepareLeaderOrderRequest{Pool: poolAddr,
			Kind: socialtraderv1.PrepareLeaderOrderRequest_KIND_SETTLE_QUEUE, MaxLevels: 2})
		require.NoError(t, err)
		require.Equal(t, poolAddr, settle.GetTo())
		require.Equal(t, "0x"+common.Bytes2Hex(chain.StrategyPoolABI().Methods["settleQueue"].ID), settle.GetData()[:10])
		require.Empty(t, res.GetMembership().GetPreviewAssets(), "no pool reader wired in this handler test")
	})
}
