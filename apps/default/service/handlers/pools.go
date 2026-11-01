package handlers

import (
	"context"
	"math/big"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"connectrpc.com/connect/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/pitabwire/frame/v3/security"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// PoolsServer serves PoolService.
type PoolsServer struct {
	pools *business.PoolService

	socialtraderv1connect.UnimplementedPoolServiceHandler
}

// NewPoolsServer creates the PoolService handler.
func NewPoolsServer(pools *business.PoolService) *PoolsServer {
	return &PoolsServer{pools: pools}
}

// ListPools returns every indexed pool.
func (s *PoolsServer) ListPools(
	ctx context.Context, _ *socialtraderv1.ListPoolsRequest,
) (*socialtraderv1.ListPoolsResponse, error) {
	views, err := s.pools.List(ctx)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	out := make([]*socialtraderv1.Pool, 0, len(views))
	for _, v := range views {
		out = append(out, poolToAPI(v))
	}
	return &socialtraderv1.ListPoolsResponse{Pools: out}, nil
}

// GetPool returns one pool by address or room reference.
func (s *PoolsServer) GetPool(
	ctx context.Context, req *socialtraderv1.GetPoolRequest,
) (*socialtraderv1.GetPoolResponse, error) {
	view, err := s.pools.Get(ctx, req.GetPool())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &socialtraderv1.GetPoolResponse{Pool: poolToAPI(view)}, nil
}

// GetMembership returns a wallet's position in a pool.
func (s *PoolsServer) GetMembership(
	ctx context.Context, req *socialtraderv1.GetMembershipRequest,
) (*socialtraderv1.GetMembershipResponse, error) {
	m, err := s.pools.Membership(ctx, req.GetPool(), req.GetWallet())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &socialtraderv1.GetMembershipResponse{Membership: &socialtraderv1.Membership{
		Pool: m.Pool, Wallet: m.Wallet, Shares: m.Shares, ShareBps: m.ShareBps,
		ValueQuote: m.ValueQuote, QueuedShares: m.QueuedShares,
		PreviewAssets: m.PreviewAssets, PreviewFee: m.PreviewFee,
	}}, nil
}

// GetPoolPerformance returns the NAV series and derived figures.
func (s *PoolsServer) GetPoolPerformance(
	ctx context.Context, req *socialtraderv1.GetPoolPerformanceRequest,
) (*socialtraderv1.GetPoolPerformanceResponse, error) {
	perf, err := s.pools.Performance(ctx, req.GetPool(), req.GetFromBlock(), int(req.GetLimit()))
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	series := make([]*socialtraderv1.NavPoint, 0, len(perf.Series))
	for _, p := range perf.Series {
		series = append(series, &socialtraderv1.NavPoint{
			Block: p.Block, At: timestamppb.New(p.At), NavPerShare: p.NavPerShare, Nav: p.Nav,
		})
	}
	return &socialtraderv1.GetPoolPerformanceResponse{
		Series: series, ReturnBps: perf.ReturnBps, MaxDrawdownBps: perf.MaxDrawdownBps,
		AsOfBlock: perf.AsOfBlock, Tier: perf.Tier, FormulaVersion: perf.FormulaVersion,
	}, nil
}

// PreparePoolDeposit prepares deposit or depositWithPermit calldata.
func (s *PoolsServer) PreparePoolDeposit(
	ctx context.Context, req *socialtraderv1.PreparePoolDepositRequest,
) (*socialtraderv1.PreparedTx, error) {
	var permit *chain.Permit
	if p := req.GetPermit(); p != nil {
		if p.GetV() > 255 {
			return nil, invalidArgument("permit.v must fit in a byte")
		}
		permit = &chain.Permit{Deadline: p.GetDeadline(), V: uint8(p.GetV()), R: p.GetR(), S: p.GetS()}
	}
	tx, err := s.pools.PrepareDeposit(ctx, req.GetPool(), req.GetAssets(), req.GetReceiver(), req.GetMinShares(), permit, req.GetOwner())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return preparedToAPI(tx), nil
}

// PreparePoolApproval prepares the quote-token approval a deposit needs.
func (s *PoolsServer) PreparePoolApproval(
	ctx context.Context, req *socialtraderv1.PreparePoolApprovalRequest,
) (*socialtraderv1.PreparedTx, error) {
	tx, err := s.pools.PrepareDepositApproval(ctx, req.GetPool(), req.GetAssets())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return preparedToAPI(tx), nil
}

// PreparePoolRedeem prepares redeem calldata.
func (s *PoolsServer) PreparePoolRedeem(
	ctx context.Context, req *socialtraderv1.PreparePoolRedeemRequest,
) (*socialtraderv1.PreparedTx, error) {
	tx, err := s.pools.PrepareRedeem(ctx, req.GetPool(), req.GetShares(), req.GetReceiver(), req.GetMinAssets())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return preparedToAPI(tx), nil
}

// PrepareLeaderOrder prepares a leader-only pool call.
func (s *PoolsServer) PrepareLeaderOrder(
	ctx context.Context, req *socialtraderv1.PrepareLeaderOrderRequest,
) (*socialtraderv1.PreparedTx, error) {
	kind, ok := leaderOrderKinds[req.GetKind()]
	if !ok {
		return nil, invalidArgument("kind is required")
	}
	if req.GetMaxLevels() > 255 {
		return nil, invalidArgument("max_levels must fit in a byte")
	}
	tx, err := s.pools.PrepareLeaderOrder(ctx, req.GetPool(), kind, chain.LeaderOrderArgs{
		IsBid: req.GetIsBid(), Price: req.GetPrice(), BaseAmount: req.GetBaseAmount(),
		OrderID: req.GetOrderId(), MaxLevels: uint8(req.GetMaxLevels()), HintPrice: req.GetHintPrice(),
	})
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return preparedToAPI(tx), nil
}

// CreatePool creates a pool for the caller's room with the service's key.
func (s *PoolsServer) CreatePool(
	ctx context.Context, req *socialtraderv1.CreatePoolRequest,
) (*socialtraderv1.CreatePoolResponse, error) {
	profileID := security.ClaimsFromContext(ctx).GetProfileID()
	if profileID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, "a signed-in profile is required to create a pool")
	}
	res, err := s.pools.CreatePool(ctx, profileID, business.CreatePoolRequest{
		RoomRef: req.GetRoomRef(), MarketID: req.GetMarketId(),
		PerformanceFeeBps: req.GetPerformanceFeeBps(), MinLeaderSkinBps: req.GetMinLeaderSkinBps(),
		MaxTvlQuote: req.GetMaxTvlQuote(),
	})
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &socialtraderv1.CreatePoolResponse{Pool: res.Pool, TxHash: res.TxHash}, nil
}

var leaderOrderKinds = map[socialtraderv1.PrepareLeaderOrderRequest_Kind]chain.LeaderOrderKind{
	socialtraderv1.PrepareLeaderOrderRequest_KIND_LIMIT:              chain.LeaderOrderLimit,
	socialtraderv1.PrepareLeaderOrderRequest_KIND_IOC:                chain.LeaderOrderIOC,
	socialtraderv1.PrepareLeaderOrderRequest_KIND_CANCEL:             chain.LeaderOrderCancel,
	socialtraderv1.PrepareLeaderOrderRequest_KIND_CLAIM:              chain.LeaderOrderClaim,
	socialtraderv1.PrepareLeaderOrderRequest_KIND_SELL_FOR_REDEEMS:   chain.LeaderOrderSellForRedeems,
	socialtraderv1.PrepareLeaderOrderRequest_KIND_SETTLE_QUEUE:       chain.LeaderOrderSettleQueue,
	socialtraderv1.PrepareLeaderOrderRequest_KIND_CANCEL_FOR_REDEEMS: chain.LeaderOrderCancelForRedeems,
	socialtraderv1.PrepareLeaderOrderRequest_KIND_CRYSTALLIZE_FEE:    chain.LeaderOrderCrystallizeFee,
}

func poolToAPI(v business.PoolView) *socialtraderv1.Pool {
	out := &socialtraderv1.Pool{
		Address:           common.HexToAddress(v.Pool.Address).Hex(),
		MarketId:          v.Pool.MarketID,
		Leader:            common.HexToAddress(v.Pool.Leader).Hex(),
		RoomRef:           v.Pool.RoomRef,
		Nav:               "0",
		NavPerShare:       "0",
		TotalShares:       "0",
		MemberCount:       clampUint32(v.MemberCount),
		PerformanceFeeBps: uint32(v.Pool.PerformanceFeeBps),
		MinLeaderSkinBps:  uint32(v.Pool.MinLeaderSkinBps),
		MaxTvlQuote:       v.Pool.MaxTvlQuote,
		Paused:            v.Pool.Paused,
		Tier:              v.Tier,
	}
	if v.Nav != nil {
		out.Nav, out.NavPerShare, out.TotalShares, out.AsOfBlock = v.Nav.Nav, v.Nav.NavPerShare, v.Nav.TotalShares, v.Nav.Block
		out.Mark = v.Nav.Mark
	}
	return out
}

func clampUint32(n int64) uint32 {
	if n < 0 {
		return 0
	}
	if big.NewInt(n).IsUint64() && n > int64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(n)
}
