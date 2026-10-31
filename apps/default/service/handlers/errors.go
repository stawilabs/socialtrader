// Package handlers implements the Connect RPC services: validation,
// serialization and error mapping over the business layer.
package handlers

import (
	"context"
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
)

// Client-facing messages for errors whose cause must stay server-side: a
// node error can carry the RPC URL and its credentials, a database error
// the DSN.
const (
	msgChainUnavailable = "chain unavailable"
	msgInternal         = "internal error"
	msgNotFound         = "not found"
)

// toConnectError maps business errors onto Connect codes. Validation,
// permission and precondition errors keep the business layer's own reason as
// the message; infrastructure causes are logged and replaced by a generic
// message. The original error stays attached as the cause.
func toConnectError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var ce *connect.Error
	if errors.As(err, &ce) {
		return err
	}
	switch {
	case errors.Is(err, business.ErrValidation):
		return connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrPermissionDenied):
		return connect.NewError(connect.CodePermissionDenied, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrFailedPrecondition):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrAlreadyExists):
		return connect.NewError(connect.CodeAlreadyExists, err.Error()).WithCause(err)
	case data.ErrorIsNoRows(err):
		return connect.NewError(connect.CodeNotFound, msgNotFound).WithCause(err)
	case errors.Is(err, business.ErrChainUnavailable):
		// err.Error() is the business wrapper over chain.RPCError, whose text
		// names only the operation and the redacted endpoint; the node's own
		// message (which may embed the dial URL) is never rendered.
		util.Log(ctx).WithFields(map[string]any{"code": connect.CodeUnavailable.String(), "error": err.Error()}).
			Warn("handlers -- chain unavailable")
		return connect.NewError(connect.CodeUnavailable, msgChainUnavailable).WithCause(err)
	default:
		util.Log(ctx).WithFields(map[string]any{"code": connect.CodeInternal.String(), "error": err.Error()}).
			Error("handlers -- internal error")
		return connect.NewError(connect.CodeInternal, msgInternal).WithCause(err)
	}
}

// invalidArgument is a handler-level validation failure.
func invalidArgument(msg string) error {
	return connect.NewError(connect.CodeInvalidArgument, msg)
}
