package chain

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// ErrUnknownEvent is returned for a log whose topic is not a pool event.
var ErrUnknownEvent = errors.New("chain: log is not a known event")

// poolEventKinds maps IStrategyPool event names to the kinds the indexer stores.
var poolEventKinds = map[string]string{
	"Deposited":          "deposited",
	"Redeemed":           "redeemed",
	"RedeemQueued":       "redeem_queued",
	"RedeemCancelled":    "redeem_cancelled",
	"LeaderOrder":        "leader_order",
	"PerformanceFeePaid": "fee_paid",
	"MarkUpdated":        "mark_updated",
	"PausedSet":          "paused",
	"LeaderReplaced":     "leader_replaced",
	"MaxTvlSet":          "max_tvl_set",
	"PerformanceFeeSet":  "fee_set",
}

// walletFields names, per event, the address arguments whose shares change.
var walletFields = map[string][]string{
	"Deposited":       {"receiver"},
	"Redeemed":        {"owner"},
	"RedeemQueued":    {"owner"},
	"RedeemCancelled": {"owner"},
}

// PoolEventDecoded is one IStrategyPool log, ABI-decoded.
type PoolEventDecoded struct {
	// Kind is the stored event kind (deposited, redeemed, ...).
	Kind string
	Pool common.Address
	// EventKey is chain_id:tx_hash:log_index.
	EventKey  string
	Block     uint64
	BlockHash string
	TxHash    string
	LogIndex  uint
	// Payload holds every argument by ABI name; integers as decimal strings,
	// addresses in EIP-55 form, bools as bools.
	Payload map[string]any
	// Wallets are the addresses whose shares this event changed.
	Wallets []string
}

// EventKey builds the stored identity of a log.
func EventKey(chainID int64, lg types.Log) string {
	return fmt.Sprintf("%d:%s:%d", chainID, lg.TxHash.Hex(), lg.Index)
}

// PoolEventTopics returns topic0 of every IStrategyPool event, for filtering.
func PoolEventTopics() []common.Hash {
	topics := make([]common.Hash, 0, len(poolEventKinds))
	for name := range poolEventKinds {
		topics = append(topics, strategyPoolABI.Events[name].ID)
	}
	return topics
}

// DecodePoolEvent decodes an IStrategyPool log.
func DecodePoolEvent(chainID int64, lg types.Log) (PoolEventDecoded, error) {
	if len(lg.Topics) == 0 {
		return PoolEventDecoded{}, ErrUnknownEvent
	}
	ev, err := strategyPoolABI.EventByID(lg.Topics[0])
	if err != nil {
		return PoolEventDecoded{}, fmt.Errorf("%w: %s", ErrUnknownEvent, lg.Topics[0].Hex())
	}
	kind, ok := poolEventKinds[ev.Name]
	if !ok {
		return PoolEventDecoded{}, fmt.Errorf("%w: %s", ErrUnknownEvent, ev.Name)
	}
	payload, err := decodeArgs(*ev, lg)
	if err != nil {
		return PoolEventDecoded{}, fmt.Errorf("decode %s: %w", ev.Name, err)
	}
	decoded := PoolEventDecoded{
		Kind:      kind,
		Pool:      lg.Address,
		EventKey:  EventKey(chainID, lg),
		Block:     lg.BlockNumber,
		BlockHash: lg.BlockHash.Hex(),
		TxHash:    lg.TxHash.Hex(),
		LogIndex:  lg.Index,
		Payload:   payload,
	}
	for _, field := range walletFields[ev.Name] {
		if addr, ok := payload[field].(string); ok {
			decoded.Wallets = append(decoded.Wallets, addr)
		}
	}
	return decoded, nil
}

// PoolCreatedDecoded is a PoolFactory.PoolCreated log.
type PoolCreatedDecoded struct {
	Pool      common.Address
	MarketID  common.Hash
	Leader    common.Address
	RoomRef   string
	Block     uint64
	BlockHash string
	TxHash    string
	LogIndex  uint
}

// PoolCreatedTopic returns topic0 of PoolFactory.PoolCreated.
func PoolCreatedTopic() common.Hash { return poolFactoryABI.Events["PoolCreated"].ID }

// DecodePoolCreated decodes a PoolFactory.PoolCreated log.
func DecodePoolCreated(lg types.Log) (PoolCreatedDecoded, error) {
	ev := poolFactoryABI.Events["PoolCreated"]
	if len(lg.Topics) != 4 || lg.Topics[0] != ev.ID {
		return PoolCreatedDecoded{}, ErrUnknownEvent
	}
	payload, err := decodeArgs(ev, lg)
	if err != nil {
		return PoolCreatedDecoded{}, fmt.Errorf("decode PoolCreated: %w", err)
	}
	roomRef, _ := payload["roomRef"].(string)
	return PoolCreatedDecoded{
		Pool:      common.BytesToAddress(lg.Topics[1].Bytes()),
		MarketID:  lg.Topics[2],
		Leader:    common.BytesToAddress(lg.Topics[3].Bytes()),
		RoomRef:   roomRef,
		Block:     lg.BlockNumber,
		BlockHash: lg.BlockHash.Hex(),
		TxHash:    lg.TxHash.Hex(),
		LogIndex:  lg.Index,
	}, nil
}

// FillDecoded is one OrderBook.OrderMatched log.
type FillDecoded struct {
	EventKey    string
	MarketID    string
	FillID      string
	Maker       string
	Taker       string
	TakerIsBuy  bool
	Price       string
	BaseAmount  string
	QuoteAmount string
	TakerFee    string
	MakerFee    string
	Block       uint64
	BlockHash   string
	TxHash      string
	LogIndex    uint
	Book        common.Address
}

// OrderMatchedTopic returns topic0 of OrderBook.OrderMatched.
func OrderMatchedTopic() common.Hash { return orderBookABI.Events["OrderMatched"].ID }

// DecodeOrderMatched decodes an OrderBook.OrderMatched log by its ABI.
func DecodeOrderMatched(chainID int64, lg types.Log) (FillDecoded, error) {
	ev := orderBookABI.Events["OrderMatched"]
	if len(lg.Topics) != 4 || lg.Topics[0] != ev.ID {
		return FillDecoded{}, ErrUnknownEvent
	}
	payload, err := decodeArgs(ev, lg)
	if err != nil {
		return FillDecoded{}, fmt.Errorf("decode OrderMatched: %w", err)
	}
	str := func(k string) string { s, _ := payload[k].(string); return s }
	takerIsBuy, _ := payload["takerIsBuy"].(bool)
	return FillDecoded{
		EventKey:    EventKey(chainID, lg),
		MarketID:    lg.Topics[1].Hex(),
		FillID:      new(big.Int).SetBytes(lg.Topics[2].Bytes()).String(),
		Maker:       str("maker"),
		Taker:       common.BytesToAddress(lg.Topics[3].Bytes()).Hex(),
		TakerIsBuy:  takerIsBuy,
		Price:       str("price"),
		BaseAmount:  str("baseAmount"),
		QuoteAmount: str("quoteAmount"),
		TakerFee:    str("takerFeeQuote"),
		MakerFee:    str("makerFeeQuote"),
		Block:       lg.BlockNumber,
		BlockHash:   lg.BlockHash.Hex(),
		TxHash:      lg.TxHash.Hex(),
		LogIndex:    lg.Index,
		Book:        lg.Address,
	}, nil
}

// decodeArgs decodes indexed and non-indexed arguments of ev from lg into a
// map keyed by argument name, with values normalised for storage.
func decodeArgs(ev abi.Event, lg types.Log) (map[string]any, error) {
	out := map[string]any{}
	nonIndexed := map[string]any{}
	if len(lg.Data) > 0 {
		if err := ev.Inputs.UnpackIntoMap(nonIndexed, lg.Data); err != nil {
			return nil, err
		}
	}
	var indexed abi.Arguments
	for _, arg := range ev.Inputs {
		if arg.Indexed {
			indexed = append(indexed, arg)
		}
	}
	if len(indexed) > 0 {
		if len(lg.Topics) < len(indexed)+1 {
			return nil, fmt.Errorf("expected %d indexed topics, got %d", len(indexed), len(lg.Topics)-1)
		}
		if err := abi.ParseTopicsIntoMap(nonIndexed, indexed, lg.Topics[1:]); err != nil {
			return nil, err
		}
	}
	for k, v := range nonIndexed {
		out[k] = normalise(v)
	}
	return out, nil
}

func normalise(v any) any {
	switch x := v.(type) {
	case *big.Int:
		return x.String()
	case common.Address:
		return x.Hex()
	case common.Hash:
		return x.Hex()
	case [32]byte:
		return common.Hash(x).Hex()
	case uint8, uint16, uint32, uint64:
		return fmt.Sprintf("%d", x)
	default:
		return x
	}
}
