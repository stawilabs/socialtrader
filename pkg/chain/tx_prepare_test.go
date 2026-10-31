package chain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreparer_DepositAndPlaceLimit(t *testing.T) {
	p, err := NewPreparer(Addresses{
		ChainID: 31337,
		Contracts: map[string]string{
			"AssetVault": "0x1111111111111111111111111111111111111111",
			"OrderBook":  "0x2222222222222222222222222222222222222222",
			"USDC":       "0x3333333333333333333333333333333333333333",
			"wS":         "0x4444444444444444444444444444444444444444",
		},
	})
	require.NoError(t, err)

	dep, err := p.Prepare(PrepareRequest{
		Intent: "deposit",
		Params: map[string]string{"token": "0x3333333333333333333333333333333333333333", "amount": "1000000"},
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(dep.Data, "0x"))
	require.Equal(t, "0x1111111111111111111111111111111111111111", dep.To)

	pl, err := p.Prepare(PrepareRequest{
		Intent: "place_limit",
		Params: map[string]string{"side": "sell", "price": "2000000", "base_amount": "1000000000000000000"},
	})
	require.NoError(t, err)
	require.Equal(t, "0x2222222222222222222222222222222222222222", pl.To)
}

func TestPreparer_SymbolAlias(t *testing.T) {
	p, err := NewPreparer(Addresses{
		ChainID: 14601,
		Contracts: map[string]string{
			"AssetVault": "0x1111111111111111111111111111111111111111",
			"USDC":       "0x3333333333333333333333333333333333333333",
		},
	})
	require.NoError(t, err)
	tx, err := p.Prepare(PrepareRequest{
		Intent: "approve",
		Params: map[string]string{"symbol": "USDC", "amount": "1"},
	})
	require.NoError(t, err)
	require.Equal(t, "0x3333333333333333333333333333333333333333", tx.To)
}
