package business_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"github.com/stawilabs/socialtrader/pkg/chain"
)

// fakeChain is a scripted chain.Backend: a log set, a head, headers whose
// hash depends on a per-block version (so a reorg is one version bump), and
// StrategyPool views answered from poolState.
type fakeChain struct {
	mu       sync.Mutex
	head     uint64
	versions map[uint64]int // block -> header version; absent means 1
	logs     []types.Log
	pools    map[common.Address]*poolState
	// allowances answers ERC20 allowance(owner, spender) per token address.
	allowances map[common.Address]map[[2]common.Address]*big.Int
	ranges     [][2]uint64
	callErr    error
	// afterFilter runs once after the next FilterLogs, to script a chain
	// that moves while a scan is in progress.
	afterFilter func()
}

type poolState struct {
	nav, navPerShare, totalShares, maxTvl *big.Int
	leader                                common.Address
	paused                                bool
	feeBps, skinBps                       uint16
	marketID                              [32]byte
	// shares and queued are keyed by wallet then block: the latest block at
	// or below the queried block wins.
	shares map[common.Address]map[uint64]*big.Int
	queued map[common.Address]map[uint64]*big.Int
	// queuedTotal answers queuedRedeemTotalShares.
	queuedTotal int64
	// mark answers mark(); zero means 1_990_000.
	mark int64
}

func newFakeChain(head uint64) *fakeChain {
	return &fakeChain{head: head, versions: map[uint64]int{}, pools: map[common.Address]*poolState{}}
}

func (f *fakeChain) header(n uint64) *types.Header {
	v := f.versions[n]
	if v == 0 {
		v = 1
	}
	return &types.Header{Number: new(big.Int).SetUint64(n), Extra: []byte(fmt.Sprintf("v%d", v))}
}

func (f *fakeChain) hash(n uint64) common.Hash { return f.header(n).Hash() }

// reorg replaces block n and everything after it with a new version.
func (f *fakeChain) reorg(from uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for n := from; n <= f.head; n++ {
		f.versions[n]++
		if f.versions[n] == 1 {
			f.versions[n] = 2
		}
	}
	for i := range f.logs {
		if f.logs[i].BlockNumber >= from {
			f.logs[i].BlockHash = f.hash(f.logs[i].BlockNumber)
		}
	}
}

func (f *fakeChain) addLog(lg types.Log) {
	f.mu.Lock()
	defer f.mu.Unlock()
	lg.BlockHash = f.hash(lg.BlockNumber)
	if lg.TxHash == (common.Hash{}) {
		lg.TxHash = common.BytesToHash([]byte(fmt.Sprintf("tx-%d-%d", lg.BlockNumber, lg.Index)))
	}
	f.logs = append(f.logs, lg)
}

func (f *fakeChain) removeLogsAt(block uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := f.logs[:0]
	for _, lg := range f.logs {
		if lg.BlockNumber != block {
			kept = append(kept, lg)
		}
	}
	f.logs = kept
}

func (f *fakeChain) BlockNumber(_ context.Context) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.head, nil
}

func (f *fakeChain) HeaderByNumber(_ context.Context, number *big.Int) (*types.Header, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if number == nil {
		return f.header(f.head), nil
	}
	if number.Uint64() > f.head {
		return nil, ethereum.NotFound
	}
	return f.header(number.Uint64()), nil
}

func (f *fakeChain) FilterLogs(_ context.Context, q ethereum.FilterQuery) ([]types.Log, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	from, to := q.FromBlock.Uint64(), q.ToBlock.Uint64()
	f.ranges = append(f.ranges, [2]uint64{from, to})
	addrs := map[common.Address]bool{}
	for _, a := range q.Addresses {
		addrs[a] = true
	}
	topics := map[common.Hash]bool{}
	if len(q.Topics) > 0 {
		for _, t := range q.Topics[0] {
			topics[t] = true
		}
	}
	if f.afterFilter != nil {
		hook := f.afterFilter
		f.afterFilter = nil
		f.mu.Unlock()
		hook()
		f.mu.Lock()
	}
	var out []types.Log
	for _, lg := range f.logs {
		if lg.BlockNumber < from || lg.BlockNumber > to {
			continue
		}
		if len(addrs) > 0 && !addrs[lg.Address] {
			continue
		}
		if len(topics) > 0 && (len(lg.Topics) == 0 || !topics[lg.Topics[0]]) {
			continue
		}
		out = append(out, lg)
	}
	return out, nil
}

// CallContract answers StrategyPool views from poolState.
func (f *fakeChain) CallContract(_ context.Context, call ethereum.CallMsg, block *big.Int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.callErr != nil {
		return nil, f.callErr
	}
	if table, isToken := f.allowances[*call.To]; isToken {
		return answerAllowance(table, call.Data)
	}
	st, ok := f.pools[*call.To]
	if !ok {
		return nil, fmt.Errorf("fake chain: no pool at %s", call.To.Hex())
	}
	spABI := chain.StrategyPoolABI()
	method, err := spABI.MethodById(call.Data[:4])
	if err != nil {
		return nil, err
	}
	at := uint64(0)
	if block != nil {
		at = block.Uint64()
	}
	switch method.Name {
	case "nav":
		return method.Outputs.Pack(st.nav)
	case "navPerShare":
		return method.Outputs.Pack(st.navPerShare)
	case "totalShares":
		return method.Outputs.Pack(st.totalShares)
	case "maxTvlQuote":
		return method.Outputs.Pack(st.maxTvl)
	case "leader":
		return method.Outputs.Pack(st.leader)
	case "paused":
		return method.Outputs.Pack(st.paused)
	case "performanceFeeBps":
		return method.Outputs.Pack(st.feeBps)
	case "minLeaderSkinBps":
		return method.Outputs.Pack(st.skinBps)
	case "marketId":
		return method.Outputs.Pack(st.marketID)
	case "queuedRedeemTotalShares":
		return method.Outputs.Pack(big.NewInt(st.queuedTotal))
	case "mark":
		if st.mark == 0 {
			return method.Outputs.Pack(big.NewInt(1_990_000))
		}
		return method.Outputs.Pack(big.NewInt(st.mark))
	case "previewRedeem":
		// Scripted 1:1 payout with a 1% fee so tests can assert exact figures.
		args, uerr := method.Inputs.Unpack(call.Data[4:])
		if uerr != nil {
			return nil, uerr
		}
		shares, _ := args[0].(*big.Int)
		return method.Outputs.Pack(new(big.Int).Set(shares), new(big.Int).Div(shares, big.NewInt(100)))
	case "shares", "queuedShares":
		args, uerr := method.Inputs.Unpack(call.Data[4:])
		if uerr != nil {
			return nil, uerr
		}
		wallet, _ := args[0].(common.Address)
		table := st.shares
		if method.Name == "queuedShares" {
			table = st.queued
		}
		return method.Outputs.Pack(latestAtOrBefore(table[wallet], at))
	}
	return nil, errors.New("fake chain: unsupported view " + method.Name)
}

func latestAtOrBefore(byBlock map[uint64]*big.Int, at uint64) *big.Int {
	best, found := uint64(0), false
	for b := range byBlock {
		if (at == 0 || b <= at) && (!found || b > best) {
			best, found = b, true
		}
	}
	if !found {
		return big.NewInt(0)
	}
	return byBlock[best]
}

// packEvent builds a log for ev with the given indexed topics and data args.
func packEvent(ev abi.Event, addr common.Address, block uint64, index uint, indexed []common.Hash, data ...any) types.Log {
	packed, err := ev.Inputs.NonIndexed().Pack(data...)
	if err != nil {
		panic(err)
	}
	return types.Log{
		Address:     addr,
		Topics:      append([]common.Hash{ev.ID}, indexed...),
		Data:        packed,
		BlockNumber: block,
		Index:       index,
	}
}

func addrTopic(a common.Address) common.Hash { return common.BytesToHash(a.Bytes()) }

// fakeEmitter records emitted events.
type fakeEmitter struct {
	mu    sync.Mutex
	names []string
	kinds []string
}

type kinder interface{ GetKind() string }

func (e *fakeEmitter) Emit(_ context.Context, name string, payload any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.names = append(e.names, name)
	if k, ok := payload.(kinder); ok {
		e.kinds = append(e.kinds, k.GetKind())
	}
	return nil
}

func (e *fakeEmitter) kindsSeen() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.kinds...)
}

// replaceFrom rewrites every block from `from` with a new version and moves
// the head to newHead, which may be below the old head: the shape of a node
// that was reset, or a database that outlived the chain it indexed.
func (f *fakeChain) replaceFrom(from, newHead uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	last := max(f.head, newHead)
	for n := from; n <= last; n++ {
		f.versions[n]++
		if f.versions[n] == 1 {
			f.versions[n] = 2
		}
	}
	f.head = newHead
	for i := range f.logs {
		if f.logs[i].BlockNumber >= from {
			f.logs[i].BlockHash = f.hash(f.logs[i].BlockNumber)
		}
	}
}

// addToken makes token an ERC20 that answers allowance (0 until setAllowance).
func (f *fakeChain) addToken(token common.Address) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.allowances == nil {
		f.allowances = map[common.Address]map[[2]common.Address]*big.Int{}
	}
	if f.allowances[token] == nil {
		f.allowances[token] = map[[2]common.Address]*big.Int{}
	}
}

// setAllowance makes token answer allowance(owner, spender) with amount.
func (f *fakeChain) setAllowance(token, owner, spender common.Address, amount *big.Int) {
	f.addToken(token)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allowances[token][[2]common.Address{owner, spender}] = amount
}

func answerAllowance(table map[[2]common.Address]*big.Int, data []byte) ([]byte, error) {
	erc := chain.ERC20ABI()
	method, err := erc.MethodById(data[:4])
	if err != nil {
		return nil, err
	}
	if method.Name != "allowance" {
		return nil, fmt.Errorf("fake chain: token only answers allowance, got %s", method.Name)
	}
	args, err := method.Inputs.Unpack(data[4:])
	if err != nil {
		return nil, err
	}
	v := table[[2]common.Address{args[0].(common.Address), args[1].(common.Address)}]
	if v == nil {
		v = big.NewInt(0)
	}
	return method.Outputs.Pack(v)
}
