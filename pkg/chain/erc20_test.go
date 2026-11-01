package chain

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

const (
	tokenAddr   = "0x3333333333333333333333333333333333333333"
	poolAddr    = "0x4444444444444444444444444444444444444444"
	ownerAddr   = "0x5555555555555555555555555555555555555555"
	vaultAddr   = "0x1111111111111111111111111111111111111111"
	spenderDesc = "Approve 0x4444…4444 to pull 1000000 tokens"
)

func TestPreparer_ERC20ApproveTargetsTheGivenSpender(t *testing.T) {
	p, err := NewPreparer(Addresses{ChainID: 14601, Contracts: map[string]string{"AssetVault": vaultAddr, "USDC": tokenAddr}})
	require.NoError(t, err)

	tx, err := p.ERC20Approve(tokenAddr, poolAddr, "1000000")
	require.NoError(t, err)
	want, err := ERC20ABI().Pack("approve", common.HexToAddress(poolAddr), big.NewInt(1000000))
	require.NoError(t, err)
	require.Equal(t, tokenAddr, tx.To)
	require.Equal(t, "0x"+common.Bytes2Hex(want), tx.Data)
	require.Equal(t, int64(14601), tx.ChainID)
	require.Equal(t, spenderDesc, tx.Description)

	_, err = p.ERC20Approve(tokenAddr, "pool", "1")
	require.ErrorContains(t, err, "spender")
	_, err = p.ERC20Approve(tokenAddr, poolAddr, "-1")
	require.ErrorContains(t, err, "amount")
}

// allowanceSource answers ERC20 allowance(owner, spender) from a table.
type allowanceSource struct {
	token   common.Address
	answers map[[2]common.Address]*big.Int
	calls   int
}

func (s *allowanceSource) CallContract(_ context.Context, call ethereum.CallMsg, _ *big.Int) ([]byte, error) {
	s.calls++
	if *call.To != s.token {
		return nil, ethereum.NotFound
	}
	a := ERC20ABI()
	m, err := a.MethodById(call.Data[:4])
	if err != nil {
		return nil, err
	}
	args, err := m.Inputs.Unpack(call.Data[4:])
	if err != nil {
		return nil, err
	}
	key := [2]common.Address{args[0].(common.Address), args[1].(common.Address)}
	v := s.answers[key]
	if v == nil {
		v = big.NewInt(0)
	}
	return m.Outputs.Pack(v)
}

func TestERC20Reader_AllowanceReadsOwnerToSpender(t *testing.T) {
	src := &allowanceSource{token: common.HexToAddress(tokenAddr), answers: map[[2]common.Address]*big.Int{
		{common.HexToAddress(ownerAddr), common.HexToAddress(poolAddr)}: big.NewInt(250),
	}}
	r := NewERC20Reader(src)

	got, err := r.Allowance(context.Background(), tokenAddr, ownerAddr, poolAddr)
	require.NoError(t, err)
	require.Equal(t, int64(250), got.Int64())

	none, err := r.Allowance(context.Background(), tokenAddr, poolAddr, ownerAddr)
	require.NoError(t, err)
	require.True(t, none.Sign() == 0, "reversed pair has no allowance")

	_, err = r.Allowance(context.Background(), vaultAddr, ownerAddr, poolAddr)
	require.Error(t, err, "a non-token address cannot answer")
	_, err = r.Allowance(context.Background(), "usdc", ownerAddr, poolAddr)
	require.ErrorContains(t, err, "token")
}
