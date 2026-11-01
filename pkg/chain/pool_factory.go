package chain

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// CreatePoolParams are PoolFactory.createPool's arguments.
type CreatePoolParams struct {
	MarketID          [32]byte
	Leader            common.Address
	PerformanceFeeBps uint16
	MinLeaderSkinBps  uint16
	MaxTvlQuote       *big.Int
	RoomRef           string
}

// CreatePoolResult is the mined outcome of createPool.
type CreatePoolResult struct {
	Pool   common.Address
	TxHash common.Hash
	Block  uint64
}

// PoolCreator sends PoolFactory.createPool and waits for the receipt.
type PoolCreator interface {
	CreatePool(ctx context.Context, p CreatePoolParams) (CreatePoolResult, error)
}

// FactoryBackend is what the factory writer needs from a node; ethclient.Client satisfies it.
type FactoryBackend interface {
	bind.ContractBackend
	bind.DeployBackend
}

// FactoryWriter is the PoolCreator over a real node and the service's signer.
type FactoryWriter struct {
	backend  FactoryBackend
	endpoint string
	signer   *Signer
	contract *bind.BoundContract
	// mu serialises createPool: one key, one nonce sequence, so concurrent
	// requests cannot race for the same nonce.
	mu sync.Mutex
}

// NewFactoryWriter binds the PoolFactory at factory. endpoint is the redacted
// node endpoint named in errors.
func NewFactoryWriter(backend FactoryBackend, endpoint string, signer *Signer, factory common.Address) *FactoryWriter {
	return &FactoryWriter{
		backend:  backend,
		endpoint: endpoint,
		signer:   signer,
		contract: bind.NewBoundContract(factory, poolFactoryABI, backend, backend, backend),
	}
}

// CreatePool sends createPool, waits for it to mine and returns the pool from
// the PoolCreated log.
func (w *FactoryWriter) CreatePool(ctx context.Context, p CreatePoolParams) (CreatePoolResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	tx, err := w.contract.Transact(w.signer.TransactOpts(ctx), "createPool",
		p.MarketID, p.Leader, p.PerformanceFeeBps, p.MinLeaderSkinBps, p.MaxTvlQuote, p.RoomRef)
	if err != nil {
		return CreatePoolResult{}, newRPCError("createPool", w.endpoint, err)
	}
	receipt, err := bind.WaitMined(ctx, w.backend, tx.Hash())
	if err != nil {
		return CreatePoolResult{}, newRPCError("createPool "+tx.Hash().Hex()+" wait mined", w.endpoint, err)
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return CreatePoolResult{}, fmt.Errorf("createPool %s reverted", tx.Hash().Hex())
	}
	for _, lg := range receipt.Logs {
		created, derr := DecodePoolCreated(*lg)
		if derr != nil {
			continue
		}
		return CreatePoolResult{Pool: created.Pool, TxHash: tx.Hash(), Block: receipt.BlockNumber.Uint64()}, nil
	}
	return CreatePoolResult{}, errors.New("createPool: receipt has no PoolCreated log")
}
