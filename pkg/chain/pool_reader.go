package chain

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
)

// PoolSnapshot is a StrategyPool's state at a block.
type PoolSnapshot struct {
	Nav               *big.Int
	NavPerShare       *big.Int
	TotalShares       *big.Int
	Leader            common.Address
	Paused            bool
	PerformanceFeeBps uint16
	MinLeaderSkinBps  uint16
	MaxTvlQuote       *big.Int
	MarketID          [32]byte
	// QueuedRedeemShares are the shares waiting in the redeem queue.
	QueuedRedeemShares *big.Int
	// Mark is the pool's bounded mark price (quote per 1e18 base).
	Mark *big.Int
}

// PoolReader reads StrategyPool views with eth_call.
type PoolReader struct {
	call CallSource
}

// NewPoolReader creates a pool reader over a call source.
func NewPoolReader(call CallSource) *PoolReader {
	return &PoolReader{call: call}
}

// Snapshot reads the pool's state at block (nil for latest).
func (r *PoolReader) Snapshot(ctx context.Context, pool common.Address, block *big.Int) (PoolSnapshot, error) {
	var snap PoolSnapshot
	var err error
	if snap.Nav, err = r.bigInt(ctx, pool, block, "nav"); err != nil {
		return snap, err
	}
	if snap.NavPerShare, err = r.bigInt(ctx, pool, block, "navPerShare"); err != nil {
		return snap, err
	}
	if snap.TotalShares, err = r.bigInt(ctx, pool, block, "totalShares"); err != nil {
		return snap, err
	}
	if snap.MaxTvlQuote, err = r.bigInt(ctx, pool, block, "maxTvlQuote"); err != nil {
		return snap, err
	}
	if snap.QueuedRedeemShares, err = r.bigInt(ctx, pool, block, "queuedRedeemTotalShares"); err != nil {
		return snap, err
	}
	if snap.Mark, err = r.bigInt(ctx, pool, block, "mark"); err != nil {
		return snap, err
	}
	out, err := r.view(ctx, pool, block, "leader")
	if err != nil {
		return snap, err
	}
	snap.Leader, _ = out[0].(common.Address)
	if out, err = r.view(ctx, pool, block, "paused"); err != nil {
		return snap, err
	}
	snap.Paused, _ = out[0].(bool)
	if out, err = r.view(ctx, pool, block, "performanceFeeBps"); err != nil {
		return snap, err
	}
	snap.PerformanceFeeBps, _ = out[0].(uint16)
	if out, err = r.view(ctx, pool, block, "minLeaderSkinBps"); err != nil {
		return snap, err
	}
	snap.MinLeaderSkinBps, _ = out[0].(uint16)
	if out, err = r.view(ctx, pool, block, "marketId"); err != nil {
		return snap, err
	}
	snap.MarketID, _ = out[0].([32]byte)
	return snap, nil
}

// Shares reads a wallet's shares and queued shares at block (nil for latest).
func (r *PoolReader) Shares(
	ctx context.Context, pool, wallet common.Address, block *big.Int,
) (shares, queued *big.Int, err error) {
	if shares, err = r.bigInt(ctx, pool, block, "shares", wallet); err != nil {
		return nil, nil, err
	}
	if queued, err = r.bigInt(ctx, pool, block, "queuedShares", wallet); err != nil {
		return nil, nil, err
	}
	return shares, queued, nil
}

// PreviewRedeem reads what redeeming shares would pay now and the fee taken.
func (r *PoolReader) PreviewRedeem(
	ctx context.Context, pool common.Address, shares, block *big.Int,
) (assets, fee *big.Int, err error) {
	out, err := r.view(ctx, pool, block, "previewRedeem", shares)
	if err != nil {
		return nil, nil, err
	}
	if len(out) < 2 {
		return nil, nil, fmt.Errorf("previewRedeem: unexpected output")
	}
	assets, _ = out[0].(*big.Int)
	fee, _ = out[1].(*big.Int)
	if assets == nil || fee == nil {
		return nil, nil, fmt.Errorf("previewRedeem: unexpected output types")
	}
	return assets, fee, nil
}

func (r *PoolReader) bigInt(
	ctx context.Context, pool common.Address, block *big.Int, method string, args ...any,
) (*big.Int, error) {
	out, err := r.view(ctx, pool, block, method, args...)
	if err != nil {
		return nil, err
	}
	v, ok := out[0].(*big.Int)
	if !ok {
		return nil, fmt.Errorf("%s: unexpected output %T", method, out[0])
	}
	return v, nil
}

func (r *PoolReader) view(
	ctx context.Context, pool common.Address, block *big.Int, method string, args ...any,
) ([]any, error) {
	data, err := strategyPoolABI.Pack(method, args...)
	if err != nil {
		return nil, fmt.Errorf("pack %s: %w", method, err)
	}
	raw, err := r.call.CallContract(ctx, ethereum.CallMsg{To: &pool, Data: data}, block)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	out, err := strategyPoolABI.Methods[method].Outputs.Unpack(raw)
	if err != nil {
		return nil, fmt.Errorf("unpack %s: %w", method, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: empty output", method)
	}
	return out, nil
}
