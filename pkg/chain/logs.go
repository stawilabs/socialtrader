package chain

import (
	"context"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
)

// LogSource is what the indexer needs from a node: logs, the head and block
// headers (for reorg detection).
type LogSource interface {
	FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error)
	BlockNumber(ctx context.Context) (uint64, error)
	HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error)
}

// CallSource is what the readers need from a node: eth_call at a block.
type CallSource interface {
	CallContract(ctx context.Context, call ethereum.CallMsg, blockNumber *big.Int) ([]byte, error)
}

// Backend is a node that serves both logs and calls.
type Backend interface {
	LogSource
	CallSource
}

// Client is the service's node connection. Every error it returns is an
// RPCError naming the operation and the redacted endpoint, never the node's
// own message (which can embed the dial URL and its credentials).
type Client struct {
	eth      *ethclient.Client
	endpoint string
}

var _ Backend = (*Client)(nil)

// Dial connects to the JSON-RPC endpoint.
func Dial(ctx context.Context, rpcURL string) (*Client, error) {
	endpoint := RedactEndpoint(rpcURL)
	eth, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return nil, newRPCError("dial", endpoint, err)
	}
	return &Client{eth: eth, endpoint: endpoint}, nil
}

// Endpoint is the redacted endpoint (scheme and host).
func (c *Client) Endpoint() string { return c.endpoint }

// Close closes the connection.
func (c *Client) Close() { c.eth.Close() }

// Raw exposes the underlying client for bind (transactions); its errors are
// wrapped by the callers that use it.
func (c *Client) Raw() *ethclient.Client { return c.eth }

// FilterLogs implements LogSource.
func (c *Client) FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error) {
	logs, err := c.eth.FilterLogs(ctx, q)
	return logs, newRPCError("eth_getLogs", c.endpoint, err)
}

// BlockNumber implements LogSource.
func (c *Client) BlockNumber(ctx context.Context) (uint64, error) {
	n, err := c.eth.BlockNumber(ctx)
	return n, newRPCError("eth_blockNumber", c.endpoint, err)
}

// HeaderByNumber implements LogSource.
func (c *Client) HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error) {
	hdr, err := c.eth.HeaderByNumber(ctx, number)
	return hdr, newRPCError("eth_getBlockByNumber", c.endpoint, err)
}

// CallContract implements CallSource.
func (c *Client) CallContract(ctx context.Context, call ethereum.CallMsg, blockNumber *big.Int) ([]byte, error) {
	out, err := c.eth.CallContract(ctx, call, blockNumber)
	return out, newRPCError("eth_call", c.endpoint, err)
}
