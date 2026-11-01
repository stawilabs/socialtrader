package chain

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
)

// ERC20Approve prepares token.approve(spender, amount) for any spender, such
// as a StrategyPool that pulls the quote asset on deposit. The vault-bound
// "approve" intent keeps its own entry point.
func (p *Preparer) ERC20Approve(token, spender, amount string) (PreparedTx, error) {
	if !common.IsHexAddress(token) {
		return PreparedTx{}, fmt.Errorf("token must be a 0x-prefixed 20-byte hex address")
	}
	if !common.IsHexAddress(spender) {
		return PreparedTx{}, fmt.Errorf("spender must be a 0x-prefixed 20-byte hex address")
	}
	n, err := parseUint("amount", amount)
	if err != nil {
		return PreparedTx{}, err
	}
	data, err := p.ercABI.Pack("approve", common.HexToAddress(spender), n)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(token, data, fmt.Sprintf("Approve %s to pull %s tokens", shortAddr(spender), n)), nil
}

func shortAddr(a string) string {
	h := common.HexToAddress(a).Hex()
	return h[:6] + "…" + h[len(h)-4:]
}

// ERC20Reader answers token views with eth_call.
type ERC20Reader struct {
	call CallSource
}

// NewERC20Reader creates a token reader over a call source.
func NewERC20Reader(call CallSource) *ERC20Reader { return &ERC20Reader{call: call} }

// Allowance returns token.allowance(owner, spender) at the latest block.
func (r *ERC20Reader) Allowance(ctx context.Context, token, owner, spender string) (*big.Int, error) {
	for name, v := range map[string]string{"token": token, "owner": owner, "spender": spender} {
		if !common.IsHexAddress(v) {
			return nil, fmt.Errorf("%s must be a 0x-prefixed 20-byte hex address", name)
		}
	}
	data, err := erc20ABI.Pack("allowance", common.HexToAddress(owner), common.HexToAddress(spender))
	if err != nil {
		return nil, err
	}
	tok := common.HexToAddress(token)
	out, err := r.call.CallContract(ctx, ethereum.CallMsg{To: &tok, Data: data}, nil)
	if err != nil {
		return nil, fmt.Errorf("allowance %s: %w", shortAddr(token), err)
	}
	vals, err := erc20ABI.Methods["allowance"].Outputs.Unpack(out)
	if err != nil || len(vals) != 1 {
		return nil, fmt.Errorf("allowance %s: malformed response", shortAddr(token))
	}
	n, ok := vals[0].(*big.Int)
	if !ok {
		return nil, fmt.Errorf("allowance %s: malformed response", shortAddr(token))
	}
	return n, nil
}
