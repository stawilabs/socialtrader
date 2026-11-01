// Package business holds the domain rules of the socialtrader service:
// markets, trading preparation, pools, the indexer, the chat link and wallet
// links. It depends on repositories and the chain package, never on HTTP.
package business

import "errors"

// Sentinel errors the handlers map to Connect codes. Wrap them with the
// specific reason so the caller learns what was wrong.
var (
	// ErrNotFound is a market, pool, membership or link that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrValidation is a request the service refuses to act on; the wrapped
	// reason names the field.
	ErrValidation = errors.New("invalid request")
	// ErrChainUnavailable is a chain read that could not be served: no reader
	// for the market or the node failed. Never an empty success.
	ErrChainUnavailable = errors.New("chain unavailable")
	// ErrBlockMissing is a block the node answered for but does not have:
	// the chain is shorter than the caller assumed. It is a reorg signal for
	// the indexer, not an outage.
	ErrBlockMissing = errors.New("block not on chain")
	// ErrUnauthenticated is a call that needs a profile but has none.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrPermissionDenied is a caller acting on something that is not theirs.
	ErrPermissionDenied = errors.New("permission denied")
	// ErrFailedPrecondition is a call the deployment cannot serve yet (a
	// missing key, an unlinked wallet).
	ErrFailedPrecondition = errors.New("failed precondition")
	// ErrAlreadyExists is a create for something that is already there.
	ErrAlreadyExists = errors.New("already exists")
)
