package health_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/apps/default/service/health"
)

type headFn func(ctx context.Context) (uint64, error)

func (f headFn) BlockNumber(ctx context.Context) (uint64, error) { return f(ctx) }

func TestChainChecker(t *testing.T) {
	ok := health.ChainChecker{Head: headFn(func(context.Context) (uint64, error) { return 10, nil })}
	require.Equal(t, "chain", ok.Name())
	require.NoError(t, ok.CheckHealth())

	down := health.ChainChecker{Head: headFn(func(context.Context) (uint64, error) {
		return 0, errors.New("rpc down")
	})}
	require.Error(t, down.CheckHealth())

	slow := health.ChainChecker{Timeout: 20 * time.Millisecond, Head: headFn(func(ctx context.Context) (uint64, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	})}
	start := time.Now()
	require.Error(t, slow.CheckHealth(), "a node that does not answer within the timeout is not ready")
	require.Less(t, time.Since(start), 2*time.Second)
}
