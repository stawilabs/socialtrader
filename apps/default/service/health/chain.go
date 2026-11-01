package health

import (
	"context"
	"errors"
	"time"

	"github.com/pitabwire/util"
)

// chainHealthTimeout bounds how long the node may take to answer the probe.
const chainHealthTimeout = 3 * time.Second

// HeadSource reports the chain head.
type HeadSource interface {
	BlockNumber(ctx context.Context) (uint64, error)
}

// ChainChecker reports the node as healthy only when it answers
// eth_blockNumber within Timeout (3 s by default). Books, portfolios and
// pool views cannot be served without it, so readiness requires it.
type ChainChecker struct {
	Head    HeadSource
	Timeout time.Duration
}

// Name implements frame.NamedChecker.
func (ChainChecker) Name() string { return "chain" }

// CheckHealth implements frame.Checker.
func (c ChainChecker) CheckHealth() error {
	if c.Head == nil {
		return errors.New("no chain backend configured")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = chainHealthTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if _, err := c.Head.BlockNumber(ctx); err != nil {
		// The error text is chain.RPCError's redacted form; it is safe to return.
		util.Log(ctx).WithError(err).Debug("health -- chain probe failed")
		return err
	}
	return nil
}
