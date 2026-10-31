package chain

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// PreparedTx is suggested calldata for wallet signing (non-custodial).
type PreparedTx struct {
	To          string `json:"to"`
	Data        string `json:"data"`
	Value       string `json:"value"`
	ChainID     int64  `json:"chain_id"`
	Description string `json:"description"`
}

type PrepareRequest struct {
	Intent string            `json:"intent"`
	Params map[string]string `json:"params"`
}

// Preparer builds transaction calldata from intents.
type Preparer struct {
	Addrs   Addresses
	ChainID int64
	obABI   abi.ABI
	vABI    abi.ABI
	ercABI  abi.ABI
}

// NewPreparer creates a preparer for the deployment in addrs.
func NewPreparer(addrs Addresses) (*Preparer, error) {
	cid := addrs.ChainID
	if cid == 0 {
		return nil, fmt.Errorf("addresses: chainId is required")
	}
	return &Preparer{Addrs: addrs, ChainID: cid, obABI: orderBookABI, vABI: vaultABI, ercABI: erc20ABI}, nil
}

func (p *Preparer) Prepare(req PrepareRequest) (PreparedTx, error) {
	switch strings.ToLower(req.Intent) {
	case "approve":
		return p.approve(req.Params)
	case "deposit":
		return p.deposit(req.Params)
	case "withdraw":
		return p.withdraw(req.Params)
	case "claim_to_free":
		return p.claimToFree(req.Params)
	case "place_limit":
		return p.placeLimit(req.Params)
	case "place_ioc":
		return p.placeIoc(req.Params)
	case "cancel":
		return p.cancel(req.Params)
	case "mint": // mock token faucet, local networks only
		if !p.Addrs.IsLocal() {
			return PreparedTx{}, fmt.Errorf("intent mint is only available on local networks")
		}
		return p.mint(req.Params)
	default:
		return PreparedTx{}, fmt.Errorf("unknown intent %q", req.Intent)
	}
}

func (p *Preparer) approve(params map[string]string) (PreparedTx, error) {
	token, err := p.addrParam(params, "token")
	if err != nil {
		return PreparedTx{}, err
	}
	amount, err := parseUint("amount", params["amount"])
	if err != nil {
		return PreparedTx{}, err
	}
	spender := p.Addrs.Contracts["AssetVault"]
	if spender == "" {
		return PreparedTx{}, fmt.Errorf("AssetVault address missing")
	}
	data, err := p.ercABI.Pack("approve", common.HexToAddress(spender), amount)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(token, data, "Approve vault to spend tokens"), nil
}

func (p *Preparer) deposit(params map[string]string) (PreparedTx, error) {
	token, err := p.addrParam(params, "token")
	if err != nil {
		return PreparedTx{}, err
	}
	amount, err := parseUint("amount", params["amount"])
	if err != nil {
		return PreparedTx{}, err
	}
	vault := p.Addrs.Contracts["AssetVault"]
	data, err := p.vABI.Pack("deposit", common.HexToAddress(token), amount)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(vault, data, "Deposit into AssetVault"), nil
}

func (p *Preparer) withdraw(params map[string]string) (PreparedTx, error) {
	token, err := p.addrParam(params, "token")
	if err != nil {
		return PreparedTx{}, err
	}
	amount, err := parseUint("amount", params["amount"])
	if err != nil {
		return PreparedTx{}, err
	}
	vault := p.Addrs.Contracts["AssetVault"]
	data, err := p.vABI.Pack("withdraw", common.HexToAddress(token), amount)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(vault, data, "Withdraw free balance"), nil
}

func (p *Preparer) claimToFree(params map[string]string) (PreparedTx, error) {
	token, err := p.addrParam(params, "token")
	if err != nil {
		return PreparedTx{}, err
	}
	amount, err := parseUint("amount", params["amount"])
	if err != nil {
		return PreparedTx{}, err
	}
	vault := p.Addrs.Contracts["AssetVault"]
	data, err := p.vABI.Pack("claimToFree", common.HexToAddress(token), amount)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(vault, data, "Claim filled proceeds to free"), nil
}

func (p *Preparer) placeLimit(params map[string]string) (PreparedTx, error) {
	isBid := strings.EqualFold(params["side"], "buy") || strings.EqualFold(params["is_bid"], "true")
	price, err := parseUint("price", params["price"])
	if err != nil {
		return PreparedTx{}, err
	}
	baseAmt, err := parseUint("base_amount", params["base_amount"])
	if err != nil {
		return PreparedTx{}, err
	}
	book := p.bookAddrFromParams(params)
	if book == "" {
		return PreparedTx{}, fmt.Errorf("order book address missing for market")
	}
	data, err := p.obABI.Pack("placeLimit", isBid, price, baseAmt)
	if err != nil {
		return PreparedTx{}, err
	}
	side := "sell"
	if isBid {
		side = "buy"
	}
	return p.tx(book, data, fmt.Sprintf("Place limit %s", side)), nil
}

func (p *Preparer) placeIoc(params map[string]string) (PreparedTx, error) {
	isBuy := strings.EqualFold(params["side"], "buy") || strings.EqualFold(params["is_buy"], "true")
	price, err := parseUint("price", params["price"])
	if err != nil {
		return PreparedTx{}, err
	}
	baseAmt, err := parseUint("base_amount", params["base_amount"])
	if err != nil {
		return PreparedTx{}, err
	}
	maxLevels := uint8(5)
	book := p.bookAddrFromParams(params)
	if book == "" {
		return PreparedTx{}, fmt.Errorf("order book address missing for market")
	}
	data, err := p.obABI.Pack("placeIoc", isBuy, price, baseAmt, maxLevels)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(book, data, "Place IOC order"), nil
}

func (p *Preparer) cancel(params map[string]string) (PreparedTx, error) {
	id, err := parseUint("order_id", params["order_id"])
	if err != nil || !id.IsUint64() {
		return PreparedTx{}, fmt.Errorf("order_id must be a uint64 decimal")
	}
	book := p.bookAddrFromParams(params)
	if book == "" {
		return PreparedTx{}, fmt.Errorf("order book address missing for market")
	}
	data, err := p.obABI.Pack("cancel", id.Uint64())
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(book, data, "Cancel order"), nil
}

func (p *Preparer) mint(params map[string]string) (PreparedTx, error) {
	token, err := p.addrParam(params, "token")
	if err != nil {
		return PreparedTx{}, err
	}
	to, err := p.addrParam(params, "to")
	if err != nil {
		return PreparedTx{}, err
	}
	amount, err := parseUint("amount", params["amount"])
	if err != nil {
		return PreparedTx{}, err
	}
	data, err := p.ercABI.Pack("mint", common.HexToAddress(to), amount)
	if err != nil {
		return PreparedTx{}, err
	}
	return p.tx(token, data, "Mint mock tokens (local faucet)"), nil
}

func (p *Preparer) bookAddr() string {
	return p.Addrs.Contracts["OrderBook"]
}

// bookAddrFromParams prefers explicit order_book (multi-market) then market key then default.
func (p *Preparer) bookAddrFromParams(params map[string]string) string {
	if ob := params["order_book"]; ob != "" {
		return ob
	}
	if mid := params["market"]; mid != "" {
		if m, ok := p.Addrs.Markets[mid]; ok && m.OrderBook != "" {
			return m.OrderBook
		}
	}
	if m, ok := p.Addrs.Markets["S_USDC"]; ok && m.OrderBook != "" {
		return m.OrderBook
	}
	return p.bookAddr()
}

// addrParam resolves an address parameter, accepting the token symbol alias
// (symbol=USDC|wS|S) for the token key, and names the field when invalid.
func (p *Preparer) addrParam(params map[string]string, key string) (string, error) {
	v := params[key]
	if v == "" && key == "token" {
		switch strings.ToUpper(params["symbol"]) {
		case "USDC":
			v = p.Addrs.Contracts["USDC"]
		case "WS", "S":
			v = p.Addrs.Contracts["wS"]
		}
	}
	if !common.IsHexAddress(v) {
		return "", fmt.Errorf("%s must be a 0x-prefixed 20-byte hex address (or symbol USDC|wS)", key)
	}
	return v, nil
}

func (p *Preparer) tx(to string, data []byte, desc string) PreparedTx {
	return PreparedTx{
		To:          to,
		Data:        "0x" + hex.EncodeToString(data),
		Value:       "0",
		ChainID:     p.ChainID,
		Description: desc,
	}
}
