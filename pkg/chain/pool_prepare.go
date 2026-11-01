package chain

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

// Permit is an EIP-2612 permit signed by the depositor for the pool.
type Permit struct {
	Deadline string
	V        uint8
	R        string
	S        string
}

// LeaderOrderKind selects the leader-only StrategyPool function to call.
type LeaderOrderKind string

// Leader order kinds.
const (
	LeaderOrderLimit          LeaderOrderKind = "limit"
	LeaderOrderIOC            LeaderOrderKind = "ioc"
	LeaderOrderCancel         LeaderOrderKind = "cancel"
	LeaderOrderClaim          LeaderOrderKind = "claim"
	LeaderOrderSellForRedeems LeaderOrderKind = "sell_for_redeems"
	// LeaderOrderSettleQueue is settleQueue(maxItems): permissionless, so anyone
	// may prepare it; MaxLevels carries maxItems.
	LeaderOrderSettleQueue LeaderOrderKind = "settle_queue"
	// LeaderOrderCancelForRedeems is cancelForRedeems(orderId): permissionless
	// while redeems are queued.
	LeaderOrderCancelForRedeems LeaderOrderKind = "cancel_for_redeems"
	// LeaderOrderCrystallizeFee is crystallizeFee(): permissionless.
	LeaderOrderCrystallizeFee LeaderOrderKind = "crystallize_fee"
)

const (
	// defaultMaxLevels bounds the fills one IOC may take when the caller sets none.
	defaultMaxLevels = 5
	// defaultSettleItems bounds the queued redeems one settleQueue pays when unset.
	defaultSettleItems = 10
)

// IsPermissionless reports whether the kind may be sent by anyone, not only
// the leader: settleQueue, claimToFree, cancelForRedeems and crystallizeFee.
func (k LeaderOrderKind) IsPermissionless() bool {
	switch k {
	case LeaderOrderSettleQueue, LeaderOrderClaim, LeaderOrderCancelForRedeems, LeaderOrderCrystallizeFee:
		return true
	default:
		return false
	}
}

// LeaderOrderArgs are the arguments of a leader order; unused fields are ignored.
type LeaderOrderArgs struct {
	IsBid      bool
	Price      string
	BaseAmount string
	OrderID    uint64
	MaxLevels  uint8
	HintPrice  string
	// Token is the vault token to claim (claim kind).
	Token string
}

// PoolDeposit prepares StrategyPool.deposit, or depositWithPermit when permit
// is given, for receiver. minShares is the slippage floor (empty = 0).
func (p *Preparer) PoolDeposit(pool, assets, receiver, minShares string, permit *Permit) (PreparedTx, error) {
	poolAddr, err := parseAddress("pool", pool)
	if err != nil {
		return PreparedTx{}, err
	}
	amount, err := parseUint("assets", assets)
	if err != nil {
		return PreparedTx{}, err
	}
	receiverAddr, err := parseAddress("receiver", receiver)
	if err != nil {
		return PreparedTx{}, err
	}
	floor, err := parseUintOrZero("min_shares", minShares)
	if err != nil {
		return PreparedTx{}, err
	}
	if permit == nil {
		data, packErr := strategyPoolABI.Pack("deposit", amount, receiverAddr, floor)
		if packErr != nil {
			return PreparedTx{}, packErr
		}
		return p.tx(poolAddr.Hex(), data, "Commit quote to the pool"), nil
	}
	deadline, err := parseUint("permit.deadline", permit.Deadline)
	if err != nil {
		return PreparedTx{}, err
	}
	r, err := parseBytes32("permit.r", permit.R)
	if err != nil {
		return PreparedTx{}, err
	}
	s, err := parseBytes32("permit.s", permit.S)
	if err != nil {
		return PreparedTx{}, err
	}
	data, err := strategyPoolABI.Pack("depositWithPermit", amount, receiverAddr, floor, deadline, permit.V, r, s)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(poolAddr.Hex(), data, "Commit quote to the pool (with permit)"), nil
}

// PoolRedeem prepares StrategyPool.redeem of shares to receiver. minAssets is
// the slippage floor (empty = 0).
func (p *Preparer) PoolRedeem(pool, shares, receiver, minAssets string) (PreparedTx, error) {
	poolAddr, err := parseAddress("pool", pool)
	if err != nil {
		return PreparedTx{}, err
	}
	amount, err := parseUint("shares", shares)
	if err != nil {
		return PreparedTx{}, err
	}
	receiverAddr, err := parseAddress("receiver", receiver)
	if err != nil {
		return PreparedTx{}, err
	}
	floor, err := parseUintOrZero("min_assets", minAssets)
	if err != nil {
		return PreparedTx{}, err
	}
	data, err := strategyPoolABI.Pack("redeem", amount, receiverAddr, floor)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(poolAddr.Hex(), data, "Redeem pool shares"), nil
}

// PoolLeaderOrder prepares one of the leader-only pool functions. The
// contract enforces onlyLeader; the service only encodes.
func (p *Preparer) PoolLeaderOrder(pool string, kind LeaderOrderKind, args LeaderOrderArgs) (PreparedTx, error) {
	poolAddr, err := parseAddress("pool", pool)
	if err != nil {
		return PreparedTx{}, err
	}
	var (
		data []byte
		desc string
	)
	switch kind {
	case LeaderOrderLimit:
		data, desc, err = p.leaderLimit(args)
	case LeaderOrderIOC:
		data, desc, err = p.leaderIoc(args)
	case LeaderOrderCancel:
		data, err = strategyPoolABI.Pack("cancel", args.OrderID)
		desc = "Cancel pool order"
	case LeaderOrderClaim:
		data, desc, err = p.leaderClaim(args)
	case LeaderOrderSellForRedeems:
		data, desc, err = p.leaderSell(args)
	case LeaderOrderSettleQueue:
		items := uint64(args.MaxLevels)
		if items == 0 {
			items = defaultSettleItems
		}
		data, err = strategyPoolABI.Pack("settleQueue", new(big.Int).SetUint64(items))
		desc = "Settle queued redeems"
	case LeaderOrderCancelForRedeems:
		data, err = strategyPoolABI.Pack("cancelForRedeems", args.OrderID)
		desc = "Cancel a pool order to free quote for queued redeems"
	case LeaderOrderCrystallizeFee:
		data, err = strategyPoolABI.Pack("crystallizeFee")
		desc = "Crystallize the performance fee above the high-water mark"
	default:
		return PreparedTx{}, fmt.Errorf("unknown leader order kind %q", kind)
	}
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(poolAddr.Hex(), data, desc), nil
}

func (p *Preparer) leaderLimit(args LeaderOrderArgs) ([]byte, string, error) {
	price, err := parseUint("price", args.Price)
	if err != nil {
		return nil, "", err
	}
	base, err := parseUint("base_amount", args.BaseAmount)
	if err != nil {
		return nil, "", err
	}
	side := "sell"
	if args.IsBid {
		side = "buy"
	}
	if args.HintPrice != "" {
		hint, hintErr := parseUint("hint_price", args.HintPrice)
		if hintErr != nil {
			return nil, "", hintErr
		}
		data, packErr := strategyPoolABI.Pack("placeLimitHinted", args.IsBid, price, base, hint)
		return data, "Pool limit " + side + " (hinted)", packErr
	}
	data, err := strategyPoolABI.Pack("placeLimit", args.IsBid, price, base)
	return data, "Pool limit " + side, err
}

func (p *Preparer) leaderIoc(args LeaderOrderArgs) ([]byte, string, error) {
	price, err := parseUint("price", args.Price)
	if err != nil {
		return nil, "", err
	}
	base, err := parseUint("base_amount", args.BaseAmount)
	if err != nil {
		return nil, "", err
	}
	levels := args.MaxLevels
	if levels == 0 {
		levels = defaultMaxLevels
	}
	data, err := strategyPoolABI.Pack("placeIoc", args.IsBid, price, base, levels)
	return data, "Pool IOC order", err
}

func (p *Preparer) leaderClaim(args LeaderOrderArgs) ([]byte, string, error) {
	token, err := parseAddress("token", args.Token)
	if err != nil {
		return nil, "", err
	}
	amount, err := parseUint("base_amount", args.BaseAmount)
	if err != nil {
		return nil, "", err
	}
	data, err := strategyPoolABI.Pack("claimToFree", token, amount)
	return data, "Claim pool proceeds to free", err
}

func (p *Preparer) leaderSell(args LeaderOrderArgs) ([]byte, string, error) {
	base, err := parseUint("base_amount", args.BaseAmount)
	if err != nil {
		return nil, "", err
	}
	price, err := parseUint("price", args.Price)
	if err != nil {
		return nil, "", err
	}
	levels := args.MaxLevels
	if levels == 0 {
		levels = defaultMaxLevels
	}
	data, err := strategyPoolABI.Pack("sellInventoryForRedeems", base, price, levels)
	return data, "Sell pool inventory for queued redeems", err
}

// parseAddress validates a hex address, naming the field in the error.
func parseAddress(field, value string) (common.Address, error) {
	value = strings.TrimSpace(value)
	if !common.IsHexAddress(value) {
		return common.Address{}, fmt.Errorf("%s must be a 0x-prefixed 20-byte hex address", field)
	}
	return common.HexToAddress(value), nil
}

// parseUint parses a non-negative decimal integer, naming the field in the error.
func parseUint(field, value string) (*big.Int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, fmt.Errorf("%s is required", field)
	}
	v, ok := new(big.Int).SetString(value, 10)
	if !ok || v.Sign() < 0 {
		return nil, fmt.Errorf("%s must be a non-negative decimal integer, got %q", field, value)
	}
	return v, nil
}

// parseUintOrZero is parseUint with an empty value meaning zero.
func parseUintOrZero(field, value string) (*big.Int, error) {
	if strings.TrimSpace(value) == "" {
		return big.NewInt(0), nil
	}
	return parseUint(field, value)
}

func parseBytes32(field, value string) ([32]byte, error) {
	var out [32]byte
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(value), "0x"))
	if err != nil || len(b) != 32 {
		return out, fmt.Errorf("%s must be 32 bytes of hex", field)
	}
	copy(out[:], b)
	return out, nil
}
