// Package indexer provides an in-process fill indexer for leaderboard and verification tiers.
package indexer

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

// OrderMatched topic0 = keccak256("OrderMatched(bytes32,uint256,address,address,uint256,bool,uint128,uint128,uint256,uint256,uint256)")
// Actual event has indexed marketId, fillId, taker — recompute from ABI string in contracts.
var orderMatchedTopic = crypto.Keccak256Hash([]byte(
	"OrderMatched(bytes32,uint256,address,address,uint256,bool,uint128,uint128,uint256,uint256,uint256)",
))

// Fill is a normalized fill for leaderboard aggregation.
type Fill struct {
	MarketID    string `json:"market_id"`
	FillID      string `json:"fill_id"`
	Maker       string `json:"maker"`
	Taker       string `json:"taker"`
	TakerIsBuy  bool   `json:"taker_is_buy"`
	Price       string `json:"price"`
	BaseAmount  string `json:"base_amount"`
	QuoteAmount string `json:"quote_amount"`
	Block       uint64 `json:"block"`
	TxHash      string `json:"tx_hash"`
}

// TraderStats aggregates fills for a trader address.
type TraderStats struct {
	Address      string  `json:"address"`
	FillCount    int     `json:"fill_count"`
	MakerFills   int     `json:"maker_fills"`
	TakerFills   int     `json:"taker_fills"`
	QuoteVolume  string  `json:"quote_volume"` // sum of quote notional as decimal string
	LastBlock    uint64  `json:"last_block"`
	Verification string  `json:"verification_tier"` // indexed | finalized
	Score        float64 `json:"score"`
}

// FillIndex polls OrderMatched logs and maintains an in-memory leaderboard.
type FillIndex struct {
	mu         sync.RWMutex
	client     *ethclient.Client
	books      map[string]common.Address // market path id -> book
	fills      []Fill
	byTrader   map[string]*traderAccum
	head       uint64
	startBlock uint64
	reorgDepth uint64
	running    atomicBool
}

type traderAccum struct {
	address    string
	fillCount  int
	makerFills int
	takerFills int
	quoteVol   *big.Int
	lastBlock  uint64
}

type atomicBool struct{ v uint32 }

func (a *atomicBool) Set(b bool) {
	if b {
		a.v = 1
	} else {
		a.v = 0
	}
}
func (a *atomicBool) Get() bool { return a.v == 1 }

func NewFillIndex(rpcURL string, books map[string]string, reorgDepth uint64) (*FillIndex, error) {
	if reorgDepth == 0 {
		reorgDepth = 10
	}
	cli, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, err
	}
	m := make(map[string]common.Address, len(books))
	for id, addr := range books {
		if addr == "" {
			continue
		}
		m[id] = common.HexToAddress(addr)
	}
	head, err := cli.BlockNumber(context.Background())
	if err != nil {
		cli.Close()
		return nil, err
	}
	start := uint64(0)
	if head > 5000 {
		start = head - 5000 // bound bootstrap window
	}
	return &FillIndex{
		client:     cli,
		books:      m,
		byTrader:   map[string]*traderAccum{},
		head:       head,
		startBlock: start,
		reorgDepth: reorgDepth,
	}, nil
}

func (idx *FillIndex) Close() {
	idx.running.Set(false)
	if idx.client != nil {
		idx.client.Close()
	}
}

func (idx *FillIndex) Head() uint64 {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.head
}

// Run polls logs until ctx done.
func (idx *FillIndex) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 3 * time.Second
	}
	idx.running.Set(true)
	// Initial catch-up
	if err := idx.poll(ctx); err != nil {
		slog.Warn("indexer bootstrap", "err", err)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			idx.running.Set(false)
			return
		case <-t.C:
			if err := idx.poll(ctx); err != nil {
				slog.Warn("indexer poll", "err", err)
			}
		}
	}
}

func (idx *FillIndex) poll(ctx context.Context) error {
	head, err := idx.client.BlockNumber(ctx)
	if err != nil {
		return err
	}
	idx.mu.Lock()
	from := idx.startBlock
	if len(idx.fills) > 0 {
		// resume from last processed + 1, re-scan reorg window
		last := idx.fills[len(idx.fills)-1].Block
		if last+1 > idx.reorgDepth {
			from = last + 1 - idx.reorgDepth
		} else {
			from = 0
		}
		// rebuild from from by clearing and re-fetching is expensive; for LP use append-only with de-dupe
	}
	idx.mu.Unlock()

	if from > head {
		from = head
	}

	addrs := make([]common.Address, 0, len(idx.books))
	for _, a := range idx.books {
		addrs = append(addrs, a)
	}
	if len(addrs) == 0 {
		idx.mu.Lock()
		idx.head = head
		idx.mu.Unlock()
		return nil
	}

	// Chunk large ranges
	const maxSpan = uint64(2000)
	for start := from; start <= head; {
		end := start + maxSpan - 1
		if end > head {
			end = head
		}
		q := ethereum.FilterQuery{
			FromBlock: new(big.Int).SetUint64(start),
			ToBlock:   new(big.Int).SetUint64(end),
			Addresses: addrs,
			Topics:    [][]common.Hash{{orderMatchedTopic}},
		}
		logs, err := idx.client.FilterLogs(ctx, q)
		if err != nil {
			return fmt.Errorf("filter logs %d-%d: %w", start, end, err)
		}
		idx.ingest(logs, head)
		if end == head {
			break
		}
		start = end + 1
	}
	idx.mu.Lock()
	idx.head = head
	idx.startBlock = head // next poll uses reorg window from last fill
	idx.mu.Unlock()
	return nil
}

func (idx *FillIndex) ingest(logs []types.Log, chainHead uint64) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	seen := make(map[string]struct{}, len(idx.fills))
	for _, f := range idx.fills {
		seen[f.TxHash+":"+f.FillID] = struct{}{}
	}

	for _, lg := range logs {
		f, err := parseOrderMatched(lg)
		if err != nil {
			continue
		}
		key := f.TxHash + ":" + f.FillID
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		idx.fills = append(idx.fills, f)
		idx.touchTrader(f.Maker, f, true)
		idx.touchTrader(f.Taker, f, false)
		_ = chainHead
	}
	// Cap memory
	if len(idx.fills) > 50_000 {
		idx.fills = idx.fills[len(idx.fills)-40_000:]
		// rebuild accumulators
		idx.byTrader = map[string]*traderAccum{}
		for _, f := range idx.fills {
			idx.touchTrader(f.Maker, f, true)
			idx.touchTrader(f.Taker, f, false)
		}
	}
}

func (idx *FillIndex) touchTrader(addr string, f Fill, isMaker bool) {
	addr = strings.ToLower(addr)
	a, ok := idx.byTrader[addr]
	if !ok {
		a = &traderAccum{address: addr, quoteVol: big.NewInt(0)}
		idx.byTrader[addr] = a
	}
	a.fillCount++
	if isMaker {
		a.makerFills++
	} else {
		a.takerFills++
	}
	if q, ok := new(big.Int).SetString(f.QuoteAmount, 10); ok {
		a.quoteVol.Add(a.quoteVol, q)
	}
	if f.Block > a.lastBlock {
		a.lastBlock = f.Block
	}
}

func parseOrderMatched(lg types.Log) (Fill, error) {
	// topics: [sig, marketId, fillId, taker]
	// data: maker, makerOrderId, takerIsBuy, price, baseAmount, quoteAmount, takerFee, makerFee
	if len(lg.Topics) < 4 {
		return Fill{}, fmt.Errorf("topics")
	}
	marketID := "0x" + hex.EncodeToString(lg.Topics[1].Bytes())
	fillID := new(big.Int).SetBytes(lg.Topics[2].Bytes()).String()
	taker := common.BytesToAddress(lg.Topics[3].Bytes()).Hex()

	if len(lg.Data) < 32*8 {
		return Fill{}, fmt.Errorf("data")
	}
	maker := common.BytesToAddress(lg.Data[0:32]).Hex()
	// skip makerOrderId at 32:64
	takerIsBuy := new(big.Int).SetBytes(lg.Data[64:96]).Sign() != 0
	price := new(big.Int).SetBytes(lg.Data[96:128]).String()
	baseAmt := new(big.Int).SetBytes(lg.Data[128:160]).String()
	quoteAmt := new(big.Int).SetBytes(lg.Data[160:192]).String()

	return Fill{
		MarketID:    marketID,
		FillID:      fillID,
		Maker:       maker,
		Taker:       taker,
		TakerIsBuy:  takerIsBuy,
		Price:       price,
		BaseAmount:  baseAmt,
		QuoteAmount: quoteAmt,
		Block:       lg.BlockNumber,
		TxHash:      lg.TxHash.Hex(),
	}, nil
}

// Leaderboard returns top traders by fill activity score.
func (idx *FillIndex) Leaderboard(limit int) []TraderStats {
	if limit <= 0 {
		limit = 20
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	head := idx.head
	out := make([]TraderStats, 0, len(idx.byTrader))
	for _, a := range idx.byTrader {
		tier := "indexed"
		if a.lastBlock+idx.reorgDepth <= head {
			tier = "finalized"
		}
		score := float64(a.fillCount)*10 + float64(a.makerFills)*2
		if a.quoteVol != nil {
			// tiny weight for volume (USDC 6 dec) — cap influence
			f, _ := new(big.Float).SetInt(a.quoteVol).Float64()
			score += f / 1e8
		}
		out = append(out, TraderStats{
			Address:      a.address,
			FillCount:    a.fillCount,
			MakerFills:   a.makerFills,
			TakerFills:   a.takerFills,
			QuoteVolume:  a.quoteVol.String(),
			LastBlock:    a.lastBlock,
			Verification: tier,
			Score:        score,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Score > out[j].Score
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// RecentFills returns latest fills (newest last truncated to limit).
func (idx *FillIndex) RecentFills(limit int) []Fill {
	if limit <= 0 {
		limit = 50
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	n := len(idx.fills)
	if n == 0 {
		return nil
	}
	if limit > n {
		limit = n
	}
	out := make([]Fill, limit)
	copy(out, idx.fills[n-limit:])
	return out
}
