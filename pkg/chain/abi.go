// Package chain is the service's read-only view of the protocol contracts
// (eth_call, eth_getLogs) and the calldata it prepares for wallets to sign.
// It never holds a key that can move member funds.
package chain

import (
	"bytes"
	_ "embed"
	"fmt"

	"github.com/ethereum/go-ethereum/accounts/abi"
)

// Contract ABIs, generated with `forge inspect <Contract> abi --json` from
// contracts/src; regenerate them when a contract's interface changes.
var (
	//go:embed abi/StrategyPool.json
	strategyPoolABIJSON []byte
	//go:embed abi/PoolFactory.json
	poolFactoryABIJSON []byte
	//go:embed abi/OrderBook.json
	orderBookABIJSON []byte
	//go:embed abi/AssetVault.json
	vaultABIJSON []byte
	//go:embed abi/MockERC20.json
	erc20ABIJSON []byte
)

var (
	strategyPoolABI = mustABI("StrategyPool", strategyPoolABIJSON)
	poolFactoryABI  = mustABI("PoolFactory", poolFactoryABIJSON)
	orderBookABI    = mustABI("OrderBook", orderBookABIJSON)
	vaultABI        = mustABI("AssetVault", vaultABIJSON)
	erc20ABI        = mustABI("ERC20", erc20ABIJSON)
)

// mustABI parses an embedded ABI; the files are build inputs, so a parse
// failure is a programming error caught by the package tests.
func mustABI(name string, raw []byte) abi.ABI {
	parsed, err := abi.JSON(bytes.NewReader(raw))
	if err != nil {
		panic(fmt.Sprintf("chain: embedded %s ABI is invalid: %v", name, err))
	}
	return parsed
}

// StrategyPoolABI returns the StrategyPool contract ABI.
func StrategyPoolABI() abi.ABI { return strategyPoolABI }

// PoolFactoryABI returns the PoolFactory contract ABI.
func PoolFactoryABI() abi.ABI { return poolFactoryABI }

// OrderBookABI returns the OrderBook contract ABI.
func OrderBookABI() abi.ABI { return orderBookABI }

// VaultABI returns the AssetVault contract ABI.
func VaultABI() abi.ABI { return vaultABI }

// ERC20ABI returns the ERC-20 ABI (the mock token, which also has permit and mint).
func ERC20ABI() abi.ABI { return erc20ABI }
