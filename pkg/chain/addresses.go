package chain

import (
	"encoding/json"
	"os"
	"strings"
)

// Addresses is the deploy artifact consumed by the service and clients.
type Addresses struct {
	ChainID   int64             `json:"chainId"`
	Network   string            `json:"network"`
	Contracts map[string]string `json:"contracts"`
	Markets   map[string]Market `json:"markets"`
}

type Market struct {
	MarketID  string `json:"marketId"`
	Base      string `json:"base"`
	Quote     string `json:"quote"`
	OrderBook string `json:"orderBook"`
}

// LoadAddresses reads the deploy artifact at path. An empty path yields an
// empty anvil deployment for development.
func LoadAddresses(path string) (Addresses, error) {
	if path == "" {
		return Addresses{
			ChainID:   31337,
			Network:   "anvil",
			Contracts: map[string]string{},
			Markets:   map[string]Market{},
		}, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Addresses{}, err
	}
	var a Addresses
	if err := json.Unmarshal(b, &a); err != nil {
		return Addresses{}, err
	}
	if a.Contracts == nil {
		a.Contracts = map[string]string{}
	}
	if a.Markets == nil {
		a.Markets = map[string]Market{}
	}
	return a, nil
}

// IsLocal reports whether the deployment is a local development chain, where
// the mock token faucet may be offered.
func (a Addresses) IsLocal() bool {
	switch strings.ToLower(a.Network) {
	case "anvil", "local", "local-e2e":
		return true
	}
	return a.ChainID == 31337
}

// Hash returns a short stable fingerprint of the contract addresses.
func (a Addresses) Hash() string {
	b, _ := json.Marshal(a.Contracts)
	// short stable fingerprint
	sum := uint32(2166136261)
	for _, c := range b {
		sum ^= uint32(c)
		sum *= 16777619
	}
	return strings.ToUpper(itoaHex(sum))
}

func itoaHex(v uint32) string {
	const hexdigits = "0123456789abcdef"
	if v == 0 {
		return "0"
	}
	var buf [8]byte
	i := 8
	for v > 0 {
		i--
		buf[i] = hexdigits[v&0xf]
		v >>= 4
	}
	return string(buf[i:])
}
