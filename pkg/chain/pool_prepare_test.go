package chain

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

const (
	testPool     = "0x5FbDB2315678afecb367f032d93F642f64180aa3"
	testReceiver = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
)

func newTestPreparer(t *testing.T) *Preparer {
	t.Helper()
	p, err := NewPreparer(Addresses{
		ChainID: 14601,
		Network: "sonic-testnet",
		Contracts: map[string]string{
			"AssetVault":  "0x1111111111111111111111111111111111111111",
			"OrderBook":   "0x2222222222222222222222222222222222222222",
			"USDC":        "0x3333333333333333333333333333333333333333",
			"wS":          "0x4444444444444444444444444444444444444444",
			"PoolFactory": "0x5555555555555555555555555555555555555555",
		},
	})
	require.NoError(t, err)
	return p
}

func mustHex(t *testing.T, data string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.TrimPrefix(data, "0x"))
	require.NoError(t, err)
	return b
}

func TestPoolPrepare_DepositEncodesSelectorAndArgs(t *testing.T) {
	p := newTestPreparer(t)
	tx, err := p.PoolDeposit(testPool, "1000000", testReceiver, "990000", nil)
	require.NoError(t, err)

	want, err := StrategyPoolABI().Pack("deposit", big.NewInt(1000000), common.HexToAddress(testReceiver), big.NewInt(990000))
	require.NoError(t, err)
	require.Equal(t, want, mustHex(t, tx.Data), "calldata must match abi.Pack of deposit(uint256,address,uint256)")

	// An empty min_shares is the zero floor.
	tx, err = p.PoolDeposit(testPool, "1000000", testReceiver, "", nil)
	require.NoError(t, err)
	want, err = StrategyPoolABI().Pack("deposit", big.NewInt(1000000), common.HexToAddress(testReceiver), big.NewInt(0))
	require.NoError(t, err)
	require.Equal(t, want, mustHex(t, tx.Data))
	_, err = p.PoolDeposit(testPool, "1", testReceiver, "-1", nil)
	require.ErrorContains(t, err, "min_shares")
	require.Equal(t, common.HexToAddress(testPool).Hex(), tx.To)
	require.Equal(t, int64(14601), tx.ChainID)
	require.Equal(t, "0", tx.Value)
}

func TestPoolPrepare_DepositRejectsBadInput(t *testing.T) {
	p := newTestPreparer(t)
	tests := []struct {
		name            string
		pool, assets, r string
		wantErr         string
	}{
		{"empty amount", testPool, "", testReceiver, "assets"},
		{"non-numeric amount", testPool, "12abc", testReceiver, "assets"},
		{"negative amount", testPool, "-1", testReceiver, "assets"},
		{"bad pool", "not-an-address", "1", testReceiver, "pool"},
		{"bad receiver", testPool, "1", "0x12", "receiver"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := p.PoolDeposit(tc.pool, tc.assets, tc.r, "0", nil)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr, "the reason must name the offending field")
		})
	}
}

func TestPoolPrepare_DepositWithPermitUsesPermitSelector(t *testing.T) {
	p := newTestPreparer(t)
	permit := &Permit{
		Deadline: "1800000000",
		V:        27,
		R:        "0x" + strings.Repeat("ab", 32),
		S:        "0x" + strings.Repeat("cd", 32),
	}
	tx, err := p.PoolDeposit(testPool, "5", testReceiver, "4", permit)
	require.NoError(t, err)

	var r, s [32]byte
	copy(r[:], mustHex(t, permit.R))
	copy(s[:], mustHex(t, permit.S))
	want, err := StrategyPoolABI().Pack("depositWithPermit",
		big.NewInt(5), common.HexToAddress(testReceiver), big.NewInt(4), big.NewInt(1800000000), uint8(27), r, s)
	require.NoError(t, err)
	require.Equal(t, want, mustHex(t, tx.Data))
	require.Equal(t, StrategyPoolABI().Methods["depositWithPermit"].ID, mustHex(t, tx.Data)[:4])
}

func TestPoolPrepare_RedeemEncodes(t *testing.T) {
	p := newTestPreparer(t)
	tx, err := p.PoolRedeem(testPool, "77", testReceiver, "70")
	require.NoError(t, err)
	want, err := StrategyPoolABI().Pack("redeem", big.NewInt(77), common.HexToAddress(testReceiver), big.NewInt(70))
	require.NoError(t, err)
	require.Equal(t, want, mustHex(t, tx.Data))
	tx, err = p.PoolRedeem(testPool, "77", testReceiver, "")
	require.NoError(t, err)
	want, err = StrategyPoolABI().Pack("redeem", big.NewInt(77), common.HexToAddress(testReceiver), big.NewInt(0))
	require.NoError(t, err)
	require.Equal(t, want, mustHex(t, tx.Data), "an empty min_assets is the zero floor")
}

func TestPoolPrepare_LeaderOrderKinds(t *testing.T) {
	p := newTestPreparer(t)
	spABI := StrategyPoolABI()
	pack := func(method string, args ...any) []byte {
		b, err := spABI.Pack(method, args...)
		require.NoError(t, err)
		return b
	}
	tests := []struct {
		name string
		kind LeaderOrderKind
		args LeaderOrderArgs
		want []byte
	}{
		{"limit", LeaderOrderLimit, LeaderOrderArgs{IsBid: true, Price: "2000000", BaseAmount: "1000"},
			pack("placeLimit", true, big.NewInt(2000000), big.NewInt(1000))},
		{"limit hinted", LeaderOrderLimit,
			LeaderOrderArgs{IsBid: false, Price: "2000000", BaseAmount: "1000", HintPrice: "1900000"},
			pack("placeLimitHinted", false, big.NewInt(2000000), big.NewInt(1000), big.NewInt(1900000))},
		{"ioc honours max_levels", LeaderOrderIOC,
			LeaderOrderArgs{IsBid: true, Price: "2000000", BaseAmount: "1000", MaxLevels: 7},
			pack("placeIoc", true, big.NewInt(2000000), big.NewInt(1000), uint8(7))},
		{"ioc default max_levels", LeaderOrderIOC,
			LeaderOrderArgs{IsBid: true, Price: "2000000", BaseAmount: "1000"},
			pack("placeIoc", true, big.NewInt(2000000), big.NewInt(1000), uint8(defaultMaxLevels))},
		{"cancel", LeaderOrderCancel, LeaderOrderArgs{OrderID: 42}, pack("cancel", uint64(42))},
		{"claim quote", LeaderOrderClaim, LeaderOrderArgs{Token: "0x3333333333333333333333333333333333333333", BaseAmount: "9"},
			pack("claimToFree", common.HexToAddress("0x3333333333333333333333333333333333333333"), big.NewInt(9))},
		{"cancel for redeems", LeaderOrderCancelForRedeems, LeaderOrderArgs{OrderID: 9}, pack("cancelForRedeems", uint64(9))},
		{"crystallize fee", LeaderOrderCrystallizeFee, LeaderOrderArgs{}, pack("crystallizeFee")},
		{"settle queue honours max_levels as maxItems", LeaderOrderSettleQueue, LeaderOrderArgs{MaxLevels: 3},
			pack("settleQueue", big.NewInt(3))},
		{"settle queue default", LeaderOrderSettleQueue, LeaderOrderArgs{},
			pack("settleQueue", big.NewInt(defaultSettleItems))},
		{"sell for redeems", LeaderOrderSellForRedeems,
			LeaderOrderArgs{BaseAmount: "500", Price: "1500000", MaxLevels: 3},
			pack("sellInventoryForRedeems", big.NewInt(500), big.NewInt(1500000), uint8(3))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := p.PoolLeaderOrder(testPool, tc.kind, tc.args)
			require.NoError(t, err)
			require.Equal(t, tc.want, mustHex(t, tx.Data))
			require.Equal(t, common.HexToAddress(testPool).Hex(), tx.To)
		})
	}

	_, err := p.PoolLeaderOrder(testPool, LeaderOrderKind("bogus"), LeaderOrderArgs{})
	require.Error(t, err)
	_, err = p.PoolLeaderOrder(testPool, LeaderOrderIOC, LeaderOrderArgs{IsBid: true, Price: "x", BaseAmount: "1"})
	require.ErrorContains(t, err, "price")
}

func TestPrepare_MintOnlyOnLocalNetworks(t *testing.T) {
	prod := newTestPreparer(t)
	_, err := prod.Prepare(PrepareRequest{Intent: "mint",
		Params: map[string]string{"symbol": "USDC", "to": testReceiver, "amount": "1"}})
	require.ErrorContains(t, err, "mint", "mint is a local faucet, never offered on a public network")

	local, err := NewPreparer(Addresses{ChainID: 31337, Network: "anvil",
		Contracts: map[string]string{"USDC": "0x3333333333333333333333333333333333333333"}})
	require.NoError(t, err)
	tx, err := local.Prepare(PrepareRequest{Intent: "mint",
		Params: map[string]string{"symbol": "USDC", "to": testReceiver, "amount": "1"}})
	require.NoError(t, err)
	require.Equal(t, "0x3333333333333333333333333333333333333333", strings.ToLower(tx.To))
}

func TestLeaderOrderKind_Permissionless(t *testing.T) {
	for kind, want := range map[LeaderOrderKind]bool{
		LeaderOrderLimit: false, LeaderOrderIOC: false, LeaderOrderCancel: false, LeaderOrderSellForRedeems: false,
		LeaderOrderSettleQueue: true, LeaderOrderClaim: true, LeaderOrderCancelForRedeems: true, LeaderOrderCrystallizeFee: true,
	} {
		require.Equal(t, want, kind.IsPermissionless(), string(kind))
	}
}
