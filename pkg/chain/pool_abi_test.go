package chain

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

func TestPoolABI_ExposesEveryFunctionTheServiceCalls(t *testing.T) {
	sp := StrategyPoolABI()
	for _, m := range []string{
		"deposit", "depositWithPermit", "redeem", "settleQueue", "cancelQueued",
		"placeLimit", "placeLimitHinted", "placeIoc", "cancel", "claimToFree", "sellInventoryForRedeems",
		"cancelForRedeems", "crystallizeFee", "pokeMark", "mark",
		"nav", "navPerShare", "totalShares", "shares", "queuedShares", "leader", "paused",
		"performanceFeeBps", "minLeaderSkinBps", "maxTvlQuote", "marketId",
	} {
		_, ok := sp.Methods[m]
		require.True(t, ok, "StrategyPool ABI must expose %s", m)
	}
	for _, e := range []string{"Deposited", "Redeemed", "RedeemQueued", "RedeemCancelled", "LeaderOrder",
		"PerformanceFeePaid", "MarkUpdated", "PausedSet", "LeaderReplaced", "MaxTvlSet", "PerformanceFeeSet"} {
		_, ok := sp.Events[e]
		require.True(t, ok, "StrategyPool ABI must expose event %s", e)
	}
	pf := PoolFactoryABI()
	for _, m := range []string{"pools", "poolCount", "poolByRoomRef", "createPool"} {
		_, ok := pf.Methods[m]
		require.True(t, ok, "PoolFactory ABI must expose %s", m)
	}
	_, ok := pf.Events["PoolCreated"]
	require.True(t, ok)
}

func TestDecodePoolEvent_Deposited(t *testing.T) {
	sp := StrategyPoolABI()
	ev := sp.Events["Deposited"]
	receiver := common.HexToAddress(testReceiver)
	payer := common.HexToAddress("0x9999999999999999999999999999999999999999")
	data, err := ev.Inputs.NonIndexed().Pack(big.NewInt(1_000_000), big.NewInt(999_000), big.NewInt(1_001_001_001))
	require.NoError(t, err)
	lg := types.Log{
		Address:     common.HexToAddress(testPool),
		Topics:      []common.Hash{ev.ID, common.BytesToHash(receiver.Bytes()), common.BytesToHash(payer.Bytes())},
		Data:        data,
		BlockNumber: 120,
		BlockHash:   common.HexToHash("0xb10c"),
		TxHash:      common.HexToHash("0x7a"),
		Index:       3,
	}

	decoded, err := DecodePoolEvent(14601, lg)
	require.NoError(t, err)
	require.Equal(t, "deposited", decoded.Kind)
	require.Equal(t, common.HexToAddress(testPool), decoded.Pool)
	require.Equal(t, "14601:"+lg.TxHash.Hex()+":3", decoded.EventKey)
	require.Equal(t, uint64(120), decoded.Block)
	require.Equal(t, lg.BlockHash.Hex(), decoded.BlockHash)
	require.Equal(t, receiver.Hex(), decoded.Payload["receiver"])
	require.Equal(t, payer.Hex(), decoded.Payload["payer"])
	require.Equal(t, "1000000", decoded.Payload["assets"])
	require.Equal(t, "999000", decoded.Payload["shares"])
	require.Equal(t, "1001001001", decoded.Payload["navPerShare"])
	require.Equal(t, []string{receiver.Hex()}, decoded.Wallets, "deposits change the receiver's shares")
}

func TestDecodePoolEvent_LeaderOrderAndUnknownTopic(t *testing.T) {
	sp := StrategyPoolABI()
	ev := sp.Events["LeaderOrder"]
	data, err := ev.Inputs.NonIndexed().Pack(uint64(7), true, big.NewInt(2_000_000), big.NewInt(1_000), false)
	require.NoError(t, err)
	decoded, err := DecodePoolEvent(1, types.Log{Address: common.HexToAddress(testPool),
		Topics: []common.Hash{ev.ID}, Data: data, TxHash: common.HexToHash("0x1"), Index: 0})
	require.NoError(t, err)
	require.Equal(t, "leader_order", decoded.Kind)
	require.Equal(t, "7", decoded.Payload["orderId"])
	require.Equal(t, true, decoded.Payload["isBid"])
	require.Empty(t, decoded.Wallets)

	_, err = DecodePoolEvent(1, types.Log{Topics: []common.Hash{crypto.Keccak256Hash([]byte("Nope()"))}})
	require.ErrorIs(t, err, ErrUnknownEvent)
}

func TestDecodePoolEvent_MarkUpdated(t *testing.T) {
	ev := StrategyPoolABI().Events["MarkUpdated"]
	data, err := ev.Inputs.NonIndexed().Pack(big.NewInt(1_990_000), big.NewInt(2_000_000))
	require.NoError(t, err)
	decoded, err := DecodePoolEvent(1, types.Log{Address: common.HexToAddress(testPool),
		Topics: []common.Hash{ev.ID}, Data: data, TxHash: common.HexToHash("0x2"), Index: 1})
	require.NoError(t, err)
	require.Equal(t, "mark_updated", decoded.Kind)
	require.Equal(t, "1990000", decoded.Payload["mark"])
	require.Empty(t, decoded.Wallets)
	require.Contains(t, PoolEventTopics(), ev.ID)
}

func TestDecodePoolCreated(t *testing.T) {
	pf := PoolFactoryABI()
	ev := pf.Events["PoolCreated"]
	pool := common.HexToAddress(testPool)
	leader := common.HexToAddress(testReceiver)
	marketID := crypto.Keccak256Hash([]byte("S_USDC"))
	data, err := ev.Inputs.NonIndexed().Pack("room-123")
	require.NoError(t, err)
	created, err := DecodePoolCreated(types.Log{
		Topics: []common.Hash{ev.ID, common.BytesToHash(pool.Bytes()), marketID, common.BytesToHash(leader.Bytes())},
		Data:   data, BlockNumber: 9,
	})
	require.NoError(t, err)
	require.Equal(t, pool, created.Pool)
	require.Equal(t, leader, created.Leader)
	require.Equal(t, marketID, created.MarketID)
	require.Equal(t, "room-123", created.RoomRef)
	require.Equal(t, uint64(9), created.Block)
}

func TestDecodeOrderMatched_MatchesContractLayout(t *testing.T) {
	ob := OrderBookABI()
	ev := ob.Events["OrderMatched"]
	// event OrderMatched(bytes32 indexed marketId, uint256 indexed fillId, address maker, address indexed taker,
	//   uint256 makerOrderId, bool takerIsBuy, uint128 price, uint128 baseAmount, uint256 quoteAmount,
	//   uint256 takerFeeQuote, uint256 makerFeeQuote)
	maker := common.HexToAddress("0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266")
	taker := common.HexToAddress(testReceiver)
	marketID := crypto.Keccak256Hash([]byte("S_USDC"))
	data, err := ev.Inputs.NonIndexed().Pack(maker, big.NewInt(11), true, big.NewInt(2_000_000),
		big.NewInt(5_000_000_000_000_000_000), big.NewInt(10_000_000), big.NewInt(10_000), big.NewInt(0))
	require.NoError(t, err)
	lg := types.Log{
		Address:     common.HexToAddress("0x2222222222222222222222222222222222222222"),
		Topics:      []common.Hash{ev.ID, marketID, common.BigToHash(big.NewInt(5)), common.BytesToHash(taker.Bytes())},
		Data:        data,
		BlockNumber: 77, BlockHash: common.HexToHash("0xbb"), TxHash: common.HexToHash("0xcc"), Index: 2,
	}
	fill, err := DecodeOrderMatched(31337, lg)
	require.NoError(t, err)
	require.Equal(t, marketID.Hex(), fill.MarketID)
	require.Equal(t, "5", fill.FillID)
	require.Equal(t, maker.Hex(), fill.Maker)
	require.Equal(t, taker.Hex(), fill.Taker)
	require.True(t, fill.TakerIsBuy)
	require.Equal(t, "2000000", fill.Price)
	require.Equal(t, "5000000000000000000", fill.BaseAmount)
	require.Equal(t, "10000000", fill.QuoteAmount)
	require.Equal(t, "10000", fill.TakerFee)
	require.Equal(t, "0", fill.MakerFee)
	require.Equal(t, "31337:"+lg.TxHash.Hex()+":2", fill.EventKey)
	require.Equal(t, uint64(77), fill.Block)
	require.Equal(t, OrderMatchedTopic(), ev.ID)
}
