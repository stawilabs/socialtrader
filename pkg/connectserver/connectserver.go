// Package connectserver is how the service serves Connect (v2): one error
// interceptor that keeps codes and messages on the wire, and the per-message
// limits the service mounts with. It mirrors chat's pkg/connectserver.
//
// Connect v2 sends only a locally built *connect.Error with its message. A
// plain error from a handler reaches the client as CodeUnknown with no
// message, and an error a downstream service returned as CodeInternal with
// no message. ErrorInterceptor restores the v1 wire behaviour.
package connectserver

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
)

// ErrorInterceptor converts what a handler returns into the error Connect v1
// would have sent; see ToAPI. Put it last in a server's chain, closest to the
// handler, so the interceptors outside it (tracing, logging) see the error
// the client receives.
func ErrorInterceptor() connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			return ToAPI(next(ctx, spec, stream))
		}
	}
}

// ToAPI maps err to the *connect.Error the client receives:
//
//   - a locally built *connect.Error anywhere in the chain is returned
//     unchanged;
//   - a remote one (a downstream service's verdict) keeps its code, message
//     and details;
//   - context.Canceled and context.DeadlineExceeded keep their codes;
//   - anything else is CodeUnknown with the error's text, as in v1.
//
// The original error stays attached as the cause, so errors.Is and errors.As
// still match it on the server.
func ToAPI(err error) error {
	if err == nil {
		return nil
	}
	var ce *connect.Error
	if errors.As(err, &ce) && ce != nil {
		if !ce.IsRemote() {
			return err
		}
		out := connect.NewError(ce.Code(), ce.Message()).WithCause(err)
		for _, d := range ce.Details() {
			out = out.WithDetail(d)
		}
		return out
	}
	switch {
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, err.Error()).WithCause(err)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, err.Error()).WithCause(err)
	}
	return connect.NewError(connect.CodeUnknown, err.Error()).WithCause(err)
}

// Limits are a service's per-message Connect limits. Connect v2 reads at most
// 4 MiB per message by default and sends any size.
type Limits struct {
	// ReadMaxBytes bounds one request message; a larger one fails with
	// CodeResourceExhausted when the handler receives it.
	ReadMaxBytes int
	// SendMaxBytes bounds one response message; a larger reply fails with
	// CodeResourceExhausted instead of being sent.
	SendMaxBytes int
}

// Options are the connecthttp options that apply the limits.
func (l Limits) Options() []connecthttp.Option {
	return []connecthttp.Option{
		connecthttp.WithReadMaxBytes(l.ReadMaxBytes),
		connecthttp.WithSendMaxBytes(l.SendMaxBytes),
	}
}

// Mount serves every procedure registered on server from mux with limits.
func Mount(mux connecthttp.ServeMux, server *connect.Server, limits Limits) {
	connecthttp.Mount(mux, server, limits.Options()...)
}

const (
	mib = 1 << 20

	// ReadMaxBytes bounds one request: the largest is a PrepareTx with a
	// params map, far below 1 MiB.
	ReadMaxBytes = mib

	// SendMaxBytes bounds one reply: a full NAV series or pool list.
	SendMaxBytes = 8 * mib
)

// SocialTrader returns the service's limits.
func SocialTrader() Limits {
	return Limits{ReadMaxBytes: ReadMaxBytes, SendMaxBytes: SendMaxBytes}
}
