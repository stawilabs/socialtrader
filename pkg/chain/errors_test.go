package chain

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

const secretRPC = "http://user:secret@127.0.0.1:1/x?k=v"

func assertRedacted(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	require.ErrorIs(t, err, ErrRPC)
	msg := err.Error()
	for _, leak := range []string{"secret", "user:", "k=v", "/x"} {
		require.NotContains(t, msg, leak, "rpc errors must never carry the endpoint's credentials, path or query")
	}
	require.Contains(t, msg, "127.0.0.1:1", "the redacted endpoint names the host")
}

func TestChainErrors_NeverContainCredentials(t *testing.T) {
	ctx := context.Background()
	client, err := Dial(ctx, secretRPC)
	require.NoError(t, err, "HTTP transports dial lazily")
	t.Cleanup(client.Close)
	require.Equal(t, "http://127.0.0.1:1", client.Endpoint())

	reader, err := NewReader(client, "0x2222222222222222222222222222222222222222",
		"0x1111111111111111111111111111111111111111")
	require.NoError(t, err)

	_, err = reader.BlockNumber(ctx)
	assertRedacted(t, err)
	_, err = reader.TopOfBook(ctx, 5)
	assertRedacted(t, err)
	_, err = reader.BalanceOf(ctx, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8", "0x3333333333333333333333333333333333333333")
	assertRedacted(t, err)
	_, err = reader.CheckSolvency(ctx, "0x3333333333333333333333333333333333333333")
	assertRedacted(t, err)

	pools := NewPoolReader(client)
	_, err = pools.Snapshot(ctx, common.HexToAddress("0x5FbDB2315678afecb367f032d93F642f64180aa3"), nil)
	assertRedacted(t, err)

	_, err = client.HeaderByNumber(ctx, big.NewInt(1))
	assertRedacted(t, err)
	_, err = client.FilterLogs(ctx, filterAll())
	assertRedacted(t, err)
}

func TestRedactEndpoint(t *testing.T) {
	tests := []struct{ in, want string }{
		{"http://user:secret@127.0.0.1:1/x?k=v", "http://127.0.0.1:1"},
		{"wss://rpc.example.org/key/abcdef", "wss://rpc.example.org"},
		{"https://rpc.testnet.soniclabs.com", "https://rpc.testnet.soniclabs.com"},
		{"not a url at all", "<invalid endpoint>"},
		{"", "<invalid endpoint>"},
	}
	for _, tc := range tests {
		require.Equal(t, tc.want, RedactEndpoint(tc.in), tc.in)
	}
}

func TestRPCError_IsAndUnwrap(t *testing.T) {
	cause := errors.New("dial tcp user:secret@host: refused")
	err := newRPCError("eth_blockNumber", "http://host", cause)
	require.ErrorIs(t, err, ErrRPC)
	require.ErrorIs(t, err, cause, "the cause stays reachable for errors.Is on the server")
	require.NotContains(t, err.Error(), "secret")
}

func filterAll() ethereum.FilterQuery {
	return ethereum.FilterQuery{FromBlock: big.NewInt(0), ToBlock: big.NewInt(1)}
}
