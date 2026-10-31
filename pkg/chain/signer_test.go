package chain

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

// anvilKey0 is anvil's first well-known development key.
const (
	anvilKey0  = "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"
	anvilAddr0 = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
)

func writeKey(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pool-creator.key")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestSigner_LoadsKeyFileAndSignsForChain(t *testing.T) {
	signer, err := LoadSigner(writeKey(t, anvilKey0+"\n"), 14601)
	require.NoError(t, err)
	require.Equal(t, common.HexToAddress(anvilAddr0), signer.Address())

	to := common.HexToAddress("0x5555555555555555555555555555555555555555")
	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID: big.NewInt(14601), Nonce: 1, To: &to, Gas: 100_000,
		GasFeeCap: big.NewInt(2_000_000_000), GasTipCap: big.NewInt(1_000_000_000), Data: []byte{1, 2, 3},
	})
	signed, err := signer.SignTx(tx)
	require.NoError(t, err)
	require.Equal(t, int64(14601), signed.ChainId().Int64())
	from, err := types.Sender(types.LatestSignerForChainID(big.NewInt(14601)), signed)
	require.NoError(t, err)
	require.Equal(t, signer.Address(), from, "the signature recovers to the key's address")

	opts := signer.TransactOpts(t.Context())
	require.Equal(t, signer.Address(), opts.From)
	require.NotNil(t, opts.Signer)
}

func TestSigner_AcceptsBareHexWithoutPrefix(t *testing.T) {
	signer, err := LoadSigner(writeKey(t, anvilKey0[2:]), 14601)
	require.NoError(t, err)
	require.Equal(t, common.HexToAddress(anvilAddr0), signer.Address())
}

func TestSigner_RejectsBadKeyFiles(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{"missing file", filepath.Join(t.TempDir(), "nope.key")},
		{"garbage", writeKey(t, "not a key")},
		{"empty", writeKey(t, "")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadSigner(tc.path, 14601)
			require.Error(t, err)
		})
	}
	_, err := LoadSigner(writeKey(t, anvilKey0), 0)
	require.Error(t, err, "a chain id is required so the signature cannot be replayed elsewhere")
}
