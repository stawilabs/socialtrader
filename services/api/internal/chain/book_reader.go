package chain

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

// BookLevel is one price level.
type BookLevel struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

// BookSnapshot is top of book.
type BookSnapshot struct {
	Bids           []BookLevel `json:"bids"`
	Asks           []BookLevel `json:"asks"`
	LastTradePrice string      `json:"last_trade_price"`
	BestBid        string      `json:"best_bid"`
	BestAsk        string      `json:"best_ask"`
	Stale          bool        `json:"stale,omitempty"`
	Error          string      `json:"error,omitempty"`
}

// SolvencyReport is vault held vs liability for a token.
type SolvencyReport struct {
	Token         string `json:"token"`
	Held          string `json:"held"`
	UserLiability string `json:"user_liability"`
	ProtocolFees  string `json:"protocol_fees"`
	TotalOwed     string `json:"total_owed"`
	OK            bool   `json:"ok"`
	Divergence    string `json:"divergence"` // held - owed (can be positive dust)
}

// Reader reads OrderBook + AssetVault state via eth_call.
type Reader struct {
	client *ethclient.Client
	book   common.Address
	vault  common.Address
	obABI  abi.ABI
	vABI   abi.ABI
	ercABI abi.ABI
	rpcURL string
}

func NewReader(rpcURL string, bookAddr, vaultAddr string) (*Reader, error) {
	if rpcURL == "" {
		return nil, fmt.Errorf("rpc url required")
	}
	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, err
	}
	obABI, err := orderBookABI()
	if err != nil {
		return nil, err
	}
	vABI, err := vaultABI()
	if err != nil {
		return nil, err
	}
	eABI, err := ERC20ABI()
	if err != nil {
		return nil, err
	}
	return &Reader{
		client: client,
		book:   common.HexToAddress(bookAddr),
		vault:  common.HexToAddress(vaultAddr),
		obABI:  obABI,
		vABI:   vABI,
		ercABI: eABI,
		rpcURL: rpcURL,
	}, nil
}

func (r *Reader) Close() {
	if r.client != nil {
		r.client.Close()
	}
}

func (r *Reader) RPCURL() string { return r.rpcURL }

func (r *Reader) TopOfBook(ctx context.Context, limit uint8) (BookSnapshot, error) {
	if limit == 0 {
		limit = 10
	}
	snap := BookSnapshot{Bids: []BookLevel{}, Asks: []BookLevel{}}

	bb, err := r.uint128Call(ctx, "bestBid")
	if err != nil {
		return snap, fmt.Errorf("bestBid: %w", err)
	}
	snap.BestBid = bb.String()

	ba, err := r.uint128Call(ctx, "bestAsk")
	if err != nil {
		return snap, fmt.Errorf("bestAsk: %w", err)
	}
	snap.BestAsk = ba.String()

	lt, err := r.uint128Call(ctx, "lastTradePrice")
	if err != nil {
		return snap, fmt.Errorf("lastTradePrice: %w", err)
	}
	snap.LastTradePrice = lt.String()

	data, err := r.obABI.Pack("topOfBook", limit)
	if err != nil {
		return snap, err
	}
	out, err := r.client.CallContract(ctx, ethereum.CallMsg{To: &r.book, Data: data}, nil)
	if err != nil {
		return snap, fmt.Errorf("topOfBook: %w", err)
	}
	vals, err := r.obABI.Methods["topOfBook"].Outputs.Unpack(out)
	if err != nil || len(vals) < 4 {
		return snap, fmt.Errorf("topOfBook unpack: %w", err)
	}
	bidPrices, _ := vals[0].([]*big.Int)
	bidSizes, _ := vals[1].([]*big.Int)
	askPrices, _ := vals[2].([]*big.Int)
	askSizes, _ := vals[3].([]*big.Int)

	for i := range bidPrices {
		if bidPrices[i] == nil || bidPrices[i].Sign() == 0 {
			continue
		}
		sz := "0"
		if i < len(bidSizes) && bidSizes[i] != nil {
			sz = bidSizes[i].String()
		}
		snap.Bids = append(snap.Bids, BookLevel{Price: bidPrices[i].String(), Size: sz})
	}
	for i := range askPrices {
		if askPrices[i] == nil || askPrices[i].Sign() == 0 {
			continue
		}
		sz := "0"
		if i < len(askSizes) && askSizes[i] != nil {
			sz = askSizes[i].String()
		}
		snap.Asks = append(snap.Asks, BookLevel{Price: askPrices[i].String(), Size: sz})
	}
	return snap, nil
}

func (r *Reader) uint128Call(ctx context.Context, method string) (*big.Int, error) {
	data, err := r.obABI.Pack(method)
	if err != nil {
		return nil, err
	}
	out, err := r.client.CallContract(ctx, ethereum.CallMsg{To: &r.book, Data: data}, nil)
	if err != nil {
		return nil, err
	}
	vals, err := r.obABI.Methods[method].Outputs.Unpack(out)
	if err != nil {
		return nil, err
	}
	return vals[0].(*big.Int), nil
}

// Balance is free/reserved/claimable for a user token.
type Balance struct {
	Free      string `json:"free"`
	Reserved  string `json:"reserved"`
	Claimable string `json:"claimable"`
}

func (r *Reader) BalanceOf(ctx context.Context, user, token string) (Balance, error) {
	data, err := r.vABI.Pack("balanceOf", common.HexToAddress(user), common.HexToAddress(token))
	if err != nil {
		return Balance{}, err
	}
	out, err := r.client.CallContract(ctx, ethereum.CallMsg{To: &r.vault, Data: data}, nil)
	if err != nil {
		return Balance{}, err
	}
	vals, err := r.vABI.Methods["balanceOf"].Outputs.Unpack(out)
	if err != nil {
		return Balance{}, err
	}
	return Balance{
		Free:      vals[0].(*big.Int).String(),
		Reserved:  vals[1].(*big.Int).String(),
		Claimable: vals[2].(*big.Int).String(),
	}, nil
}

func (r *Reader) ChainID(ctx context.Context) (*big.Int, error) {
	return r.client.ChainID(ctx)
}

func (r *Reader) BlockNumber(ctx context.Context) (uint64, error) {
	return r.client.BlockNumber(ctx)
}

// CheckSolvency compares ERC20 balanceOf(vault) to totalLiability(token).
func (r *Reader) CheckSolvency(ctx context.Context, token string) (SolvencyReport, error) {
	tok := common.HexToAddress(token)
	// ERC20 balanceOf(vault)
	data, err := r.ercABI.Pack("balanceOf", r.vault)
	if err != nil {
		return SolvencyReport{}, err
	}
	out, err := r.client.CallContract(ctx, ethereum.CallMsg{To: &tok, Data: data}, nil)
	if err != nil {
		return SolvencyReport{}, fmt.Errorf("token balance: %w", err)
	}
	heldVals, err := r.ercABI.Methods["balanceOf"].Outputs.Unpack(out)
	if err != nil {
		return SolvencyReport{}, err
	}
	held := heldVals[0].(*big.Int)

	// totalLiability
	data, err = r.vABI.Pack("totalLiability", tok)
	if err != nil {
		return SolvencyReport{}, err
	}
	out, err = r.client.CallContract(ctx, ethereum.CallMsg{To: &r.vault, Data: data}, nil)
	if err != nil {
		return SolvencyReport{}, fmt.Errorf("totalLiability: %w", err)
	}
	owedVals, err := r.vABI.Methods["totalLiability"].Outputs.Unpack(out)
	if err != nil {
		return SolvencyReport{}, err
	}
	owed := owedVals[0].(*big.Int)

	// protocolFees for detail
	data, err = r.vABI.Pack("protocolFees", tok)
	if err != nil {
		return SolvencyReport{}, err
	}
	out, err = r.client.CallContract(ctx, ethereum.CallMsg{To: &r.vault, Data: data}, nil)
	fees := big.NewInt(0)
	if err == nil {
		if fv, e := r.vABI.Methods["protocolFees"].Outputs.Unpack(out); e == nil {
			fees = fv[0].(*big.Int)
		}
	}
	userLiab := new(big.Int).Sub(owed, fees)
	if userLiab.Sign() < 0 {
		userLiab = big.NewInt(0)
	}
	div := new(big.Int).Sub(held, owed)
	return SolvencyReport{
		Token:         token,
		Held:          held.String(),
		UserLiability: userLiab.String(),
		ProtocolFees:  fees.String(),
		TotalOwed:     owed.String(),
		OK:            held.Cmp(owed) >= 0,
		Divergence:    div.String(),
	}, nil
}
