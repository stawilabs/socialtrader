// Package handlers implements the Connect RPC services: validation,
// serialization and error mapping over the business layer.
package handlers

import (
	"errors"

	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/data"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
)

// toConnectError maps business errors onto Connect codes, keeping the reason
// as the message so a caller learns what was wrong.
func toConnectError(err error) error {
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
	case errors.Is(err, business.ErrNotFound), data.ErrorIsNoRows(err):
		return connect.NewError(connect.CodeNotFound, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrChainUnavailable):
		return connect.NewError(connect.CodeUnavailable, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrUnauthenticated):
		return connect.NewError(connect.CodeUnauthenticated, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrPermissionDenied):
		return connect.NewError(connect.CodePermissionDenied, err.Error()).WithCause(err)
	case errors.Is(err, business.ErrFailedPrecondition):
		return connect.NewError(connect.CodeFailedPrecondition, err.Error()).WithCause(err)
	default:
		return connect.NewError(connect.CodeInternal, "internal error").WithCause(err)
	}
}

// invalidArgument is a handler-level validation failure.
func invalidArgument(msg string) error {
	return connect.NewError(connect.CodeInvalidArgument, msg)
}
