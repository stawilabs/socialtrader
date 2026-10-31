package handlers

import (
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
)

func TestToConnectError_InfrastructureCausesStayServerSide(t *testing.T) {
	cause := errors.New("dial tcp user:pass@host:8545: connection refused")
	tests := []struct {
		name string
		err  error
		code connect.Code
		msg  string
	}{
		{"chain unavailable", fmt.Errorf("%w: top of book: %w", business.ErrChainUnavailable, cause),
			connect.CodeUnavailable, "chain unavailable"},
		{"unknown infrastructure error", fmt.Errorf("insert pool: %w", cause), connect.CodeInternal, "internal error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := toConnectError(t.Context(), tc.err)
			var ce *connect.Error
			require.ErrorAs(t, got, &ce)
			require.Equal(t, tc.code, ce.Code())
			require.Equal(t, tc.msg, ce.Message())
			require.NotContains(t, ce.Message(), "host")
			require.NotContains(t, ce.Message(), "pass")
			require.ErrorIs(t, got, tc.err, "the cause stays attached for server-side matching")
		})
	}
}

func TestToConnectError_ValidationKeepsItsReason(t *testing.T) {
	got := toConnectError(t.Context(), fmt.Errorf("%w: amount must be a decimal", business.ErrValidation))
	var ce *connect.Error
	require.ErrorAs(t, got, &ce)
	require.Equal(t, connect.CodeInvalidArgument, ce.Code())
	require.Contains(t, ce.Message(), "amount must be a decimal")

	got = toConnectError(t.Context(), fmt.Errorf("%w: pool 0xabc", business.ErrNotFound))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(got))
}
