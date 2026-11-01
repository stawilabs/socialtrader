package business

import (
	"context"
	"strings"
	"time"

	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/metrics"
)

// defaultSolvencyInterval is how often the vault's solvency is re-checked.
const defaultSolvencyInterval = 60 * time.Second

// SolvencyMonitor polls vault solvency and publishes it as a gauge per token.
type SolvencyMonitor struct {
	trading *TradingService
	metrics *metrics.Metrics
}

// NewSolvencyMonitor creates the monitor.
func NewSolvencyMonitor(trading *TradingService, m *metrics.Metrics) *SolvencyMonitor {
	return &SolvencyMonitor{trading: trading, metrics: m}
}

// Check runs one solvency check and records one gauge per token: 1 when the
// vault holds at least what it owes, 0 otherwise. When the check itself
// cannot run every known token is recorded as 0, so a node outage never
// reads as "solvent".
func (sm *SolvencyMonitor) Check(ctx context.Context) error {
	reports, _, err := sm.trading.Solvency(ctx)
	if err != nil {
		for _, token := range sm.trading.KnownTokens(ctx) {
			sm.metrics.RecordSolvency(ctx, token, false)
		}
		return err
	}
	for _, rep := range reports {
		symbol, _, _ := strings.Cut(rep.Token, ":")
		sm.metrics.RecordSolvency(ctx, symbol, rep.OK)
	}
	return nil
}

// Run checks every interval until ctx ends; for the background runner.
func (sm *SolvencyMonitor) Run(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = defaultSolvencyInterval
	}
	if err := sm.Check(ctx); err != nil {
		util.Log(ctx).WithError(err).Warn("solvency -- check failed")
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := sm.Check(ctx); err != nil {
				util.Log(ctx).WithError(err).Warn("solvency -- check failed")
			}
		}
	}
}

// RunAll runs every fn until ctx ends or one of them returns an error; for
// frame.WithBackgroundConsumer, which takes a single function.
func RunAll(ctx context.Context, fns ...func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, len(fns))
	for _, fn := range fns {
		go func(run func(context.Context) error) { errs <- run(ctx) }(fn)
	}
	var first error
	for range fns {
		if err := <-errs; err != nil && first == nil {
			first = err
			cancel()
		}
	}
	return first
}
