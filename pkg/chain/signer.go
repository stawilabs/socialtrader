package chain

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

// Signer holds the ONE key the service ever has: the pool-creator key, which
// holds POOL_CREATOR_ROLE on the PoolFactory and nothing else. It can create
// pools; it can never move member funds.
type Signer struct {
	key     *ecdsa.PrivateKey
	from    common.Address
	chainID *big.Int
}

// LoadSigner reads a hex-encoded secp256k1 private key (with or without the
// 0x prefix) from path and binds it to chainID so its signatures cannot be
// replayed on another chain.
func LoadSigner(path string, chainID int64) (*Signer, error) {
	if chainID <= 0 {
		return nil, errors.New("signer: chain id is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("signer: read key file: %w", err)
	}
	hexKey := strings.TrimPrefix(strings.TrimSpace(string(raw)), "0x")
	key, err := crypto.HexToECDSA(hexKey)
	if err != nil {
		return nil, fmt.Errorf("signer: key file is not a hex private key: %w", err)
	}
	return NewSigner(key, chainID), nil
}

// NewSigner wraps an in-memory key.
func NewSigner(key *ecdsa.PrivateKey, chainID int64) *Signer {
	return &Signer{key: key, from: crypto.PubkeyToAddress(key.PublicKey), chainID: big.NewInt(chainID)}
}

// Address is the key's account.
func (s *Signer) Address() common.Address { return s.from }

// ChainID is the chain the signer is bound to.
func (s *Signer) ChainID() *big.Int { return new(big.Int).Set(s.chainID) }

// SignTx signs tx for the bound chain.
func (s *Signer) SignTx(tx *types.Transaction) (*types.Transaction, error) {
	return types.SignTx(tx, types.LatestSignerForChainID(s.chainID), s.key)
}

// TransactOpts returns bind options that sign with this key under ctx.
func (s *Signer) TransactOpts(ctx context.Context) *bind.TransactOpts {
	opts := bind.NewKeyedTransactor(s.key, s.chainID)
	opts.Context = ctx
	return opts
}
