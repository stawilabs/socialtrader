package chain

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

// fakeFactoryBackend is a bind backend that mines every sent transaction into
// a receipt it scripts, and measures how many createPool calls are in flight
// between SendTransaction and the receipt being observed.
type fakeFactoryBackend struct {
	mu        sync.Mutex
	receipts  map[common.Hash]*types.Receipt
	inFlight  atomic.Int32
	maxSeen   atomic.Int32
	status    uint64
	withLog   bool
	factory   common.Address
	sent      int
	sendDelay time.Duration
}

func newFakeFactoryBackend(factory common.Address) *fakeFactoryBackend {
	return &fakeFactoryBackend{receipts: map[common.Hash]*types.Receipt{}, status: types.ReceiptStatusSuccessful,
		withLog: true, factory: factory}
}

func (f *fakeFactoryBackend) CodeAt(context.Context, common.Address, *big.Int) ([]byte, error) {
	return []byte{1}, nil
}
func (f *fakeFactoryBackend) CallContract(context.Context, ethereum.CallMsg, *big.Int) ([]byte, error) {
	return nil, errors.New("not used")
}
func (f *fakeFactoryBackend) PendingCodeAt(context.Context, common.Address) ([]byte, error) {
	return []byte{1}, nil
}
func (f *fakeFactoryBackend) PendingNonceAt(context.Context, common.Address) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return uint64(f.sent), nil
}
func (f *fakeFactoryBackend) SuggestGasPrice(context.Context) (*big.Int, error) {
	return big.NewInt(1), nil
}
func (f *fakeFactoryBackend) SuggestGasTipCap(context.Context) (*big.Int, error) {
	return big.NewInt(1), nil
}
func (f *fakeFactoryBackend) EstimateGas(context.Context, ethereum.CallMsg) (uint64, error) {
	return 300_000, nil
}
func (f *fakeFactoryBackend) HeaderByNumber(context.Context, *big.Int) (*types.Header, error) {
	return &types.Header{Number: big.NewInt(42), BaseFee: big.NewInt(1)}, nil
}
func (f *fakeFactoryBackend) TransactionByHash(context.Context, common.Hash) (*types.Transaction, bool, error) {
	return nil, false, ethereum.NotFound
}
func (f *fakeFactoryBackend) FilterLogs(context.Context, ethereum.FilterQuery) ([]types.Log, error) {
	return nil, nil
}
func (f *fakeFactoryBackend) SubscribeFilterLogs(context.Context, ethereum.FilterQuery, chan<- types.Log) (ethereum.Subscription, error) {
	return nil, errors.New("not used")
}

func (f *fakeFactoryBackend) SendTransaction(_ context.Context, tx *types.Transaction) error {
	n := f.inFlight.Add(1)
	for {
		seen := f.maxSeen.Load()
		if n <= seen || f.maxSeen.CompareAndSwap(seen, n) {
			break
		}
	}
	time.Sleep(f.sendDelay)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent++
	receipt := &types.Receipt{Status: f.status, BlockNumber: big.NewInt(42), TxHash: tx.Hash()}
	if f.withLog {
		ev := poolFactoryABI.Events["PoolCreated"]
		data, _ := ev.Inputs.NonIndexed().Pack("room-x")
		pool := common.BigToAddress(big.NewInt(int64(f.sent)))
		receipt.Logs = []*types.Log{{Address: f.factory, Topics: []common.Hash{ev.ID, common.BytesToHash(pool.Bytes()),
			crypto.Keccak256Hash([]byte("S_USDC")), common.BytesToHash(common.Address{}.Bytes())}, Data: data,
			BlockNumber: 42, TxHash: tx.Hash()}}
	}
	f.receipts[tx.Hash()] = receipt
	return nil
}

func (f *fakeFactoryBackend) TransactionReceipt(_ context.Context, hash common.Hash) (*types.Receipt, error) {
	f.mu.Lock()
	r, ok := f.receipts[hash]
	f.mu.Unlock()
	if !ok {
		return nil, ethereum.NotFound
	}
	f.inFlight.Add(-1)
	return r, nil
}

func newTestWriter(t *testing.T, backend *fakeFactoryBackend) *FactoryWriter {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	return NewFactoryWriter(backend, "http://127.0.0.1:8545", NewSigner(key, 31337), backend.factory)
}

func params() CreatePoolParams {
	return CreatePoolParams{MarketID: crypto.Keccak256Hash([]byte("S_USDC")), Leader: common.HexToAddress(testReceiver),
		PerformanceFeeBps: 1000, MaxTvlQuote: big.NewInt(1), RoomRef: "room-x"}
}

func TestFactoryWriter_SerializesTransactions(t *testing.T) {
	backend := newFakeFactoryBackend(common.HexToAddress("0x5555555555555555555555555555555555555555"))
	backend.sendDelay = 5 * time.Millisecond
	w := newTestWriter(t, backend)

	var wg sync.WaitGroup
	results := make(chan error, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.CreatePool(context.Background(), params())
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	require.Equal(t, int32(1), backend.maxSeen.Load(), "createPool transactions never overlap, so nonces cannot collide")
	require.Equal(t, 10, backend.sent)
}

func TestFactoryWriter_RevertedReceipt(t *testing.T) {
	backend := newFakeFactoryBackend(common.HexToAddress("0x5555555555555555555555555555555555555555"))
	backend.status = types.ReceiptStatusFailed
	_, err := newTestWriter(t, backend).CreatePool(context.Background(), params())
	require.ErrorContains(t, err, "reverted")
}

func TestFactoryWriter_MissingPoolCreatedLog(t *testing.T) {
	backend := newFakeFactoryBackend(common.HexToAddress("0x5555555555555555555555555555555555555555"))
	backend.withLog = false
	_, err := newTestWriter(t, backend).CreatePool(context.Background(), params())
	require.ErrorContains(t, err, "no PoolCreated log")
}

func TestFactoryWriter_ReturnsPoolFromLog(t *testing.T) {
	backend := newFakeFactoryBackend(common.HexToAddress("0x5555555555555555555555555555555555555555"))
	res, err := newTestWriter(t, backend).CreatePool(context.Background(), params())
	require.NoError(t, err)
	require.Equal(t, common.BigToAddress(big.NewInt(1)), res.Pool)
	require.Equal(t, uint64(42), res.Block)
}
