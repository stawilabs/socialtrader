package chain

import (
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
)

// Minimal ABIs for eth_call — keep in sync with contracts.
const orderBookABIJSON = `[
  {"type":"function","name":"topOfBook","inputs":[{"name":"limit","type":"uint8"}],"outputs":[
    {"name":"bidPrices","type":"uint128[]"},{"name":"bidSizes","type":"uint128[]"},
    {"name":"askPrices","type":"uint128[]"},{"name":"askSizes","type":"uint128[]"}
  ],"stateMutability":"view"},
  {"type":"function","name":"bestBid","inputs":[],"outputs":[{"type":"uint128"}],"stateMutability":"view"},
  {"type":"function","name":"bestAsk","inputs":[],"outputs":[{"type":"uint128"}],"stateMutability":"view"},
  {"type":"function","name":"lastTradePrice","inputs":[],"outputs":[{"type":"uint128"}],"stateMutability":"view"},
  {"type":"function","name":"placeLimit","inputs":[
    {"name":"isBid","type":"bool"},{"name":"price","type":"uint128"},{"name":"baseAmount","type":"uint128"}
  ],"outputs":[{"name":"orderId","type":"uint64"}],"stateMutability":"nonpayable"},
  {"type":"function","name":"placeIoc","inputs":[
    {"name":"isBuy","type":"bool"},{"name":"limitPrice","type":"uint128"},
    {"name":"baseAmount","type":"uint128"},{"name":"maxLevels","type":"uint8"}
  ],"outputs":[
    {"name":"filledBase","type":"uint128"},{"name":"firstFillId","type":"uint256"},{"name":"lastFillId","type":"uint256"}
  ],"stateMutability":"nonpayable"},
  {"type":"function","name":"cancel","inputs":[{"name":"orderId","type":"uint64"}],"outputs":[],"stateMutability":"nonpayable"}
]`

const vaultABIJSON = `[
  {"type":"function","name":"balanceOf","inputs":[
    {"name":"user","type":"address"},{"name":"token","type":"address"}
  ],"outputs":[
    {"name":"freeBal","type":"uint256"},{"name":"reservedBal","type":"uint256"},{"name":"claimableBal","type":"uint256"}
  ],"stateMutability":"view"},
  {"type":"function","name":"totalLiability","inputs":[{"name":"token","type":"address"}],
   "outputs":[{"type":"uint256"}],"stateMutability":"view"},
  {"type":"function","name":"protocolFees","inputs":[{"name":"token","type":"address"}],
   "outputs":[{"type":"uint256"}],"stateMutability":"view"},
  {"type":"function","name":"deposit","inputs":[
    {"name":"token","type":"address"},{"name":"amount","type":"uint256"}
  ],"outputs":[],"stateMutability":"nonpayable"},
  {"type":"function","name":"withdraw","inputs":[
    {"name":"token","type":"address"},{"name":"amount","type":"uint256"}
  ],"outputs":[],"stateMutability":"nonpayable"},
  {"type":"function","name":"claimToFree","inputs":[
    {"name":"token","type":"address"},{"name":"amount","type":"uint256"}
  ],"outputs":[],"stateMutability":"nonpayable"}
]`

const erc20ABIJSON = `[
  {"type":"function","name":"approve","inputs":[
    {"name":"spender","type":"address"},{"name":"amount","type":"uint256"}
  ],"outputs":[{"type":"bool"}],"stateMutability":"nonpayable"},
  {"type":"function","name":"allowance","inputs":[
    {"name":"owner","type":"address"},{"name":"spender","type":"address"}
  ],"outputs":[{"type":"uint256"}],"stateMutability":"view"},
  {"type":"function","name":"balanceOf","inputs":[{"name":"account","type":"address"}],
   "outputs":[{"type":"uint256"}],"stateMutability":"view"},
  {"type":"function","name":"mint","inputs":[
    {"name":"to","type":"address"},{"name":"amount","type":"uint256"}
  ],"outputs":[],"stateMutability":"nonpayable"}
]`

func orderBookABI() (abi.ABI, error) {
	return abi.JSON(strings.NewReader(orderBookABIJSON))
}

func vaultABI() (abi.ABI, error) {
	return abi.JSON(strings.NewReader(vaultABIJSON))
}

func ERC20ABI() (abi.ABI, error) {
	return abi.JSON(strings.NewReader(erc20ABIJSON))
}
