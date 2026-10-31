package business

// Verification tiers of indexed data, as the design defines them.
const (
	// TierIndexed is data read from a block that may still reorganise.
	TierIndexed = "indexed"
	// TierFinalized is data at least reorgDepth blocks behind the head.
	TierFinalized = "finalized"
)

// Tier reports the verification tier of data at block given the head.
func Tier(block, head, reorgDepth uint64) string {
	if block+reorgDepth <= head {
		return TierFinalized
	}
	return TierIndexed
}
