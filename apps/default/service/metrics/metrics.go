// Package metrics holds the service's OpenTelemetry instruments. They are
// created on the global meter provider that Frame installs from the standard
// OTEL_* environment (see deploy/monitoring/README.md), so the exporter is a
// deployment choice, not code.
package metrics

import (
	"context"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// MeterName is the instrumentation scope of the service's metrics.
const MeterName = "socialtrader"

// Metrics are the service's instruments.
type Metrics struct {
	headLag  metric.Int64Gauge
	solvency metric.Int64Gauge
	nav      metric.Float64Gauge
	queued   metric.Float64Gauge
	dropped  metric.Int64Counter

	lastPoll atomic.Int64 // unix nanoseconds of the last successful poll; 0 = never
	now      atomic.Pointer[func() time.Time]
}

// New creates the instruments on the global meter provider.
func New() *Metrics {
	m := &Metrics{}
	defaultNow := time.Now
	m.now.Store(&defaultNow)
	meter := otel.Meter(MeterName)
	m.headLag, _ = meter.Int64Gauge("socialtrader_indexer_head_lag_blocks",
		metric.WithDescription("Chain head minus the indexed cursor after each poll"))
	m.solvency, _ = meter.Int64Gauge("socialtrader_vault_solvency_ok",
		metric.WithDescription("1 when the vault holds at least what it owes in the token, else 0"))
	m.nav, _ = meter.Float64Gauge("socialtrader_pool_nav_per_share",
		metric.WithDescription("Pool NAV per share (1e18 scale) from the latest indexed snapshot"))
	m.queued, _ = meter.Float64Gauge("socialtrader_pool_queued_redeem_shares",
		metric.WithDescription("Shares waiting in the pool's redeem queue from the latest indexed snapshot"))
	m.dropped, _ = meter.Int64Counter("socialtrader_chat_facts_dropped_total",
		metric.WithDescription("Chat room facts acknowledged without a card, by reason"))
	_, _ = meter.Float64ObservableGauge("socialtrader_indexer_last_poll_age_seconds",
		metric.WithDescription("Seconds since the indexer last completed a poll"),
		metric.WithFloat64Callback(func(_ context.Context, o metric.Float64Observer) error {
			last := m.lastPoll.Load()
			if last == 0 {
				return nil
			}
			o.Observe((*m.now.Load())().Sub(time.Unix(0, last)).Seconds())
			return nil
		}))
	return m
}

// SetClock replaces the clock the poll-age gauge reads (tests).
func (m *Metrics) SetClock(now func() time.Time) { m.now.Store(&now) }

// RecordHeadLag records how far the indexer is behind the chain head.
func (m *Metrics) RecordHeadLag(ctx context.Context, lag uint64) {
	if m == nil {
		return
	}
	m.headLag.Record(ctx, clampInt64(lag))
}

// MarkPolled records a completed poll.
func (m *Metrics) MarkPolled() {
	if m == nil {
		return
	}
	m.lastPoll.Store((*m.now.Load())().UnixNano())
}

// RecordSolvency records the solvency verdict for a token.
func (m *Metrics) RecordSolvency(ctx context.Context, token string, ok bool) {
	if m == nil {
		return
	}
	v := int64(0)
	if ok {
		v = 1
	}
	m.solvency.Record(ctx, v, metric.WithAttributes(attribute.String("token", token)))
}

// RecordPool records a pool's latest NAV per share and queued redeem shares.
func (m *Metrics) RecordPool(ctx context.Context, pool string, navPerShare, queuedShares float64) {
	if m == nil {
		return
	}
	attrs := metric.WithAttributes(attribute.String("pool", pool))
	m.nav.Record(ctx, navPerShare, attrs)
	m.queued.Record(ctx, queuedShares, attrs)
}

// FactDropped counts a chat fact acknowledged without a card.
func (m *Metrics) FactDropped(ctx context.Context, reason string) {
	if m == nil {
		return
	}
	m.dropped.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
}

func clampInt64(v uint64) int64 {
	if v > uint64(1<<62) {
		return 1 << 62
	}
	return int64(v)
}
