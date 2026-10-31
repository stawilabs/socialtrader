package chain

import (
	"errors"
	"fmt"
	"net/url"
)

// ErrRPC marks every error that came back from the node. Its text names
// only the operation and the redacted endpoint: go-ethereum's rpc errors
// embed the dial target, which may carry credentials, so the cause is kept
// for errors.Is / errors.As but never rendered.
var ErrRPC = errors.New("chain rpc error")

// RPCError is a node error with its cause hidden from Error().
type RPCError struct {
	Op       string
	Endpoint string
	cause    error
}

func newRPCError(op, endpoint string, cause error) error {
	if cause == nil {
		return nil
	}
	return &RPCError{Op: op, Endpoint: endpoint, cause: cause}
}

// Error names the operation and the redacted endpoint only.
func (e *RPCError) Error() string {
	return fmt.Sprintf("%s: %s at %s", ErrRPC.Error(), e.Op, e.Endpoint)
}

// Is matches ErrRPC.
func (e *RPCError) Is(target error) bool { return target == ErrRPC }

// Unwrap exposes the cause for errors.Is / errors.As. Callers must not log it.
func (e *RPCError) Unwrap() error { return e.cause }

// RedactEndpoint reduces an RPC URL to scheme and host: no userinfo, path or
// query, so it can be named in errors and logs.
func RedactEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "<invalid endpoint>"
	}
	return u.Scheme + "://" + u.Host
}
