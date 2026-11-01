package business_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/metrics"
	"github.com/stawilabs/socialtrader/apps/default/service/repository"
	"github.com/stawilabs/socialtrader/apps/default/tests"
)

// manualMetrics installs a manual reader as the global meter provider and
// returns a collector that reads one instrument's points by name.
func manualMetrics(t *testing.T) (*metrics.Metrics, func(name string) []point) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	t.Cleanup(func() { otel.SetMeterProvider(previous) })
	m := metrics.New()
	return m, func(name string) []point {
		var rm metricdata.ResourceMetrics
		require.NoError(t, reader.Collect(context.Background(), &rm))
		var out []point
		for _, sm := range rm.ScopeMetrics {
			for _, inst := range sm.Metrics {
				if inst.Name != name {
					continue
				}
				switch data := inst.Data.(type) {
				case metricdata.Gauge[int64]:
					for _, dp := range data.DataPoints {
						out = append(out, point{value: float64(dp.Value), attrs: dp.Attributes})
					}
				case metricdata.Gauge[float64]:
					for _, dp := range data.DataPoints {
						out = append(out, point{value: dp.Value, attrs: dp.Attributes})
					}
				case metricdata.Sum[int64]:
					for _, dp := range data.DataPoints {
						out = append(out, point{value: float64(dp.Value), attrs: dp.Attributes})
					}
				}
			}
		}
		return out
	}
}

type point struct {
	value float64
	attrs attribute.Set
}

func (p point) label(key string) string {
	v, _ := p.attrs.Value(attribute.Key(key))
	return v.AsString()
}

func single(t *testing.T, pts []point) point {
	t.Helper()
	require.Len(t, pts, 1, "expected exactly one data point, got %+v", pts)
	return pts[0]
}

type MetricsTestSuite struct {
	tests.BaseTestSuite
}

func TestMetricsTestSuite(t *testing.T) {
	suite.Run(t, new(MetricsTestSuite))
}

func (s *IndexerTestSuite) TestIndexer_RecordsHeadLagPollAgeAndPoolGauges() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		m, collect := manualMetrics(t)
		f := s.fixture(t, dep, 20)
		f.seedCreatedAndDeposit()
		f.chain.pools[poolAddr].queuedTotal = 1234
		fx := newIndexerFixture(f.ctx, f.chain, f.emitter, f.repos)
		fx.indexer.SetMetrics(m)
		require.NoError(t, fx.indexer.Poll(f.ctx))

		require.Equal(t, float64(0), single(t, collect("socialtrader_indexer_head_lag_blocks")).value,
			"the cursor caught up with the head")
		age := single(t, collect("socialtrader_indexer_last_poll_age_seconds")).value
		require.GreaterOrEqual(t, age, float64(0))
		require.Less(t, age, 5.0, "the poll just finished")

		nav := single(t, collect("socialtrader_pool_nav_per_share"))
		require.Equal(t, poolAddr.Hex(), nav.label("pool"))
		require.InDelta(t, 1e18, nav.value, 1e3)
		queued := single(t, collect("socialtrader_pool_queued_redeem_shares"))
		require.Equal(t, poolAddr.Hex(), queued.label("pool"))
		require.Equal(t, float64(1234), queued.value)

		// A poll that cannot reach the node leaves the age to grow.
		m.SetClock(func() time.Time { return time.Now().Add(90 * time.Second) })
		require.GreaterOrEqual(t, single(t, collect("socialtrader_indexer_last_poll_age_seconds")).value, 89.0)
	})
}

func TestSolvencyMonitor_RecordsOkPerToken(t *testing.T) {
	m, collect := manualMetrics(t)
	ok := newTrading(t, map[string]business.BookReader{"S_USDC": &fakeBook{block: 1}})
	mon := business.NewSolvencyMonitor(ok, m)
	require.NoError(t, mon.Check(t.Context()))
	pts := collect("socialtrader_vault_solvency_ok")
	require.Len(t, pts, 2, "one gauge per known token")
	for _, p := range pts {
		require.Equal(t, float64(1), p.value, "token %s", p.label("token"))
		require.Contains(t, []string{"USDC", "wS"}, p.label("token"))
	}

	// A node failure reports every known token as not verified solvent.
	broken := newTrading(t, map[string]business.BookReader{"S_USDC": &fakeBook{err: errors.New("rpc down")}})
	mon = business.NewSolvencyMonitor(broken, m)
	require.Error(t, mon.Check(t.Context()))
	for _, p := range collect("socialtrader_vault_solvency_ok") {
		require.Equal(t, float64(0), p.value, "token %s", p.label("token"))
	}
	require.False(t, math.IsNaN(pts[0].value))
}

func (s *MetricsTestSuite) TestChatLink_CountsDroppedFacts() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		m, collect := manualMetrics(t)
		ctx, svc := s.CreateService(t, dep)
		workMan, dbPool := s.GetRepoDeps(ctx, svc)
		pf := newPoolFixture(t, ctx, dbPool, workMan)
		pf.seedPool(t, 5)
		fake := chat.NewFake()
		link := business.NewChatLink(business.ChatLinkDeps{
			Facts: repository.NewChatFactRepository(ctx, dbPool, workMan), Pools: pf.repos.Pools,
			PoolService: pf.svc, Poster: fake, Metrics: m,
		})
		require.NoError(t, link.Handle(ctx, memberFact("d-1", "0x0000000000000000000000000000000000000bad", "ROOM_CHANGE_ACTION_MEMBER_ADDED", "s")))
		require.NoError(t, link.Handle(ctx, memberFact("d-2", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "s")))
		require.NoError(t, link.Handle(ctx, memberFact("d-2", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "s")), "duplicate")
		unbound := memberFact("d-3", poolAddr.Hex(), "ROOM_CHANGE_ACTION_MEMBER_ADDED", "s")
		unbound.RoomID = "room-other"
		require.NoError(t, link.Handle(ctx, unbound))

		byReason := map[string]float64{}
		for _, p := range collect("socialtrader_chat_facts_dropped_total") {
			byReason[p.label("reason")] = p.value
		}
		require.Equal(t, map[string]float64{"unknown_pool": 1, "duplicate": 1, "unbound_room": 1}, byReason)
		require.Len(t, fake.Posts(), 1, "the handled fact posted its card")
	})
}
