package repository

import (
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

// Column names shared by the repositories.
const (
	colModifiedAt = "modified_at"
	colBlock      = "block"
)

// lowerAddr normalises an address for storage and lookup.
func lowerAddr(addr string) string {
	return strings.ToLower(strings.TrimSpace(addr))
}

// checksumAddr returns the EIP-55 form of a hex address.
func checksumAddr(addr string) string {
	return common.HexToAddress(strings.TrimSpace(addr)).Hex()
}
