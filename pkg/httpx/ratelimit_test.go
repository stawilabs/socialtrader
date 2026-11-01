package httpx_test

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/pkg/httpx"
)

func cidrs(t *testing.T, list ...string) []*net.IPNet {
	t.Helper()
	out := make([]*net.IPNet, 0, len(list))
	for _, c := range list {
		_, n, err := net.ParseCIDR(c)
		require.NoError(t, err)
		out = append(out, n)
	}
	return out
}

func hit(h http.Handler, remote, forwardedFor string) int {
	req := httptest.NewRequest(http.MethodGet, "/v1/agent", nil)
	req.RemoteAddr = remote
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

func TestRateLimit_IgnoresSpoofedForwardedFor(t *testing.T) {
	// 1 request per second, burst 2, no trusted proxies: the key is the peer.
	rl := httpx.NewRateLimiter(1, 2, nil, 100)
	h := rl.Middleware(okHandler())

	require.Equal(t, http.StatusOK, hit(h, "203.0.113.5:4000", "10.0.0.1"))
	require.Equal(t, http.StatusOK, hit(h, "203.0.113.5:4001", "10.0.0.2"))
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.113.5:4002", "10.0.0.3"),
		"rotating X-Forwarded-For from an untrusted peer must not buy a fresh bucket")

	require.Equal(t, http.StatusOK, hit(h, "203.0.113.6:4000", ""), "another peer has its own bucket")
	require.Equal(t, "203.0.113.5", rl.KeyFor(&http.Request{RemoteAddr: "203.0.113.5:4002",
		Header: http.Header{"X-Forwarded-For": []string{"10.0.0.3"}}}))
}

func TestRateLimit_UsesForwardedForFromTrustedProxy(t *testing.T) {
	trusted := cidrs(t, "10.0.0.0/8", "192.168.1.0/24")
	rl := httpx.NewRateLimiter(1, 1, trusted, 100)
	h := rl.Middleware(okHandler())

	// Through a trusted proxy the right-most hop that is not a proxy is the client.
	require.Equal(t, "203.0.113.9", rl.KeyFor(&http.Request{RemoteAddr: "10.0.0.1:1",
		Header: http.Header{"X-Forwarded-For": []string{"198.51.100.7, 203.0.113.9, 10.0.0.2"}}}))
	// Every hop trusted: fall back to the left-most hop.
	require.Equal(t, "10.0.0.7", rl.KeyFor(&http.Request{RemoteAddr: "10.0.0.1:1",
		Header: http.Header{"X-Forwarded-For": []string{"10.0.0.7, 10.0.0.2"}}}))
	// Trusted proxy without the header: the proxy itself.
	require.Equal(t, "10.0.0.1", rl.KeyFor(&http.Request{RemoteAddr: "10.0.0.1:1", Header: http.Header{}}))
	// Garbage hops are skipped.
	require.Equal(t, "203.0.113.9", rl.KeyFor(&http.Request{RemoteAddr: "10.0.0.1:1",
		Header: http.Header{"X-Forwarded-For": []string{"203.0.113.9, not-an-ip"}}}))

	require.Equal(t, http.StatusOK, hit(h, "10.0.0.1:1", "203.0.113.9"))
	require.Equal(t, http.StatusTooManyRequests, hit(h, "10.0.0.1:2", "203.0.113.9"))
	require.Equal(t, http.StatusOK, hit(h, "10.0.0.1:3", "203.0.113.10"), "distinct clients behind the proxy")
}

func TestRateLimit_EvictsWhenFull(t *testing.T) {
	// Keys in distinct /24s so the per-prefix cap plays no part here.
	rl := httpx.NewRateLimiter(1, 1, nil, 3)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rl.SetClock(func() time.Time { return now })
	h := rl.Middleware(okHandler())
	for _, ip := range []string{"203.0.1.1", "203.0.2.1", "203.0.3.1"} {
		require.Equal(t, http.StatusOK, hit(h, ip+":1", ""))
		now = now.Add(time.Second)
	}
	require.Equal(t, 3, rl.Visitors())
	// Once the oldest visitor is past the grace period it is evicted when a
	// fourth arrives; the table never grows past maxVisitors.
	now = now.Add(time.Second)
	require.Equal(t, http.StatusOK, hit(h, "203.0.4.1:1", ""))
	require.Equal(t, 3, rl.Visitors())
	now = now.Add(2 * time.Second)
	require.Equal(t, http.StatusOK, hit(h, "203.0.1.1:1", ""), "an evicted visitor starts with a fresh bucket")
	require.Equal(t, 3, rl.Visitors())
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.1.1:2", ""))
}

func TestParseTrustedProxyCIDRs(t *testing.T) {
	nets, err := httpx.ParseCIDRs("10.0.0.0/8, 192.168.1.0/24 ,, 2001:db8::/32")
	require.NoError(t, err)
	require.Len(t, nets, 3)
	_, err = httpx.ParseCIDRs("10.0.0.0/8,nope")
	require.Error(t, err)
	nets, err = httpx.ParseCIDRs("")
	require.NoError(t, err)
	require.Empty(t, nets)
}

func TestRateLimit_IPv6SharesBucketWithinSlash64(t *testing.T) {
	rl := httpx.NewRateLimiter(1, 2, nil, 100)
	h := rl.Middleware(okHandler())

	// Three addresses in one /64: one bucket, so the third request is refused.
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:2::1]:443", ""))
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:2::2]:443", ""))
	require.Equal(t, http.StatusTooManyRequests, hit(h, "[2001:db8:1:2:ffff::9]:443", ""),
		"churning addresses inside a /64 must not reset the bucket")
	require.Equal(t, "2001:db8:1:2::/64", rl.KeyFor(&http.Request{RemoteAddr: "[2001:db8:1:2::1]:443", Header: http.Header{}}))

	// Another /64 is another client; IPv4 keeps the full address.
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:3::1]:443", ""))
	require.Equal(t, "203.0.113.5", rl.KeyFor(&http.Request{RemoteAddr: "203.0.113.5:1", Header: http.Header{}}))

	// The same applies to a client behind a trusted proxy.
	trusted := cidrs(t, "10.0.0.0/8")
	rl2 := httpx.NewRateLimiter(1, 1, trusted, 100)
	require.Equal(t, "2001:db8:1:2::/64", rl2.KeyFor(&http.Request{RemoteAddr: "10.0.0.1:1",
		Header: http.Header{"X-Forwarded-For": []string{"2001:db8:1:2::77"}}}))
}

func TestRateLimit_RecentlySeenVisitorsAreNotEvicted(t *testing.T) {
	rl := httpx.NewRateLimiter(1, 1, nil, 2)
	h := rl.Middleware(okHandler())
	require.Equal(t, http.StatusOK, hit(h, "203.0.1.1:1", ""))
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.1.1:2", ""), "throttled")
	require.Equal(t, http.StatusOK, hit(h, "203.0.2.1:1", ""))
	// The table is full of visitors seen within the last second: a newcomer
	// is served from overflow and cannot evict them, so the throttled one
	// stays throttled.
	require.Equal(t, http.StatusOK, hit(h, "203.0.3.1:1", ""))
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.1.1:3", ""),
		"churning new addresses must not reset a throttled bucket")
	require.Equal(t, 2, rl.Visitors())
}

func TestRateLimit_MultipleForwardedForLinesHandled(t *testing.T) {
	trusted := cidrs(t, "10.0.0.0/8")
	rl := httpx.NewRateLimiter(1, 1, trusted, 100)
	// Two header lines: the client's own forged line first, then the proxy's.
	// Joined in order, the right-most non-trusted hop is still the real client.
	req := &http.Request{RemoteAddr: "10.0.0.1:1", Header: http.Header{}}
	req.Header.Add("X-Forwarded-For", "198.51.100.7")
	req.Header.Add("X-Forwarded-For", "203.0.113.9, 10.0.0.2")
	require.Equal(t, "203.0.113.9", rl.KeyFor(req))

	// A forged second line with only trusted hops cannot hide the client either.
	req = &http.Request{RemoteAddr: "10.0.0.1:1", Header: http.Header{}}
	req.Header.Add("X-Forwarded-For", "203.0.113.9")
	req.Header.Add("X-Forwarded-For", "10.0.0.5")
	require.Equal(t, "203.0.113.9", rl.KeyFor(req))
}

func TestRateLimit_TableNeverExceedsCap(t *testing.T) {
	const maxVisitors = 50
	rl := httpx.NewRateLimiter(1, 1, nil, maxVisitors)
	h := rl.Middleware(okHandler())

	// maxVisitors+100 distinct keys inside one second: nothing is evictable,
	// the table must stay at the cap and the excess shares one overflow
	// bucket, so most of it is throttled instead of each key getting a burst.
	allowed, denied := 0, 0
	for i := range maxVisitors + 100 {
		// One key per /24 so the table, not the per-prefix cap, is what fills.
		code := hit(h, fmt.Sprintf("%d.%d.%d.1:1", 10+i/65536, (i/256)%256, i%256), "")
		switch code {
		case http.StatusOK:
			allowed++
		case http.StatusTooManyRequests:
			denied++
		default:
			t.Fatalf("unexpected status %d", code)
		}
	}
	require.Equal(t, maxVisitors, rl.Visitors(), "the visitor table is a hard cap")
	// Each tabled key got its burst; the 100 overflowing prefixes hash into
	// at most 256 shards, each with one burst, so at most 100 more pass.
	require.GreaterOrEqual(t, allowed, maxVisitors)
	require.LessOrEqual(t, allowed, maxVisitors+100)
	require.Equal(t, maxVisitors+100, allowed+denied)

	// A tabled visitor's bucket is untouched by the overflow churn.
	require.Equal(t, http.StatusTooManyRequests, hit(h, "10.0.0.1:2", ""))
}

func TestRateLimit_OneHostilePrefixDoesNotStarveOthers(t *testing.T) {
	// A hostile /48 churns far more /64s than the table admits: it fills its
	// per-prefix allowance, then saturates its own overflow shard. A client
	// from another prefix is still admitted with a fresh bucket.
	rl := httpx.NewRateLimiter(1, 1, nil, 64)
	h := rl.Middleware(okHandler())
	for i := range 300 {
		hit(h, fmt.Sprintf("[2001:db8:bad:%x::1]:443", i), "")
	}
	require.LessOrEqual(t, rl.Visitors(), 64)
	require.Equal(t, http.StatusTooManyRequests, hit(h, "[2001:db8:bad:ffff::1]:443", ""),
		"the hostile prefix's overflow shard is exhausted")

	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1234:1::1]:443", ""), "another /48 is unaffected")
	require.Equal(t, http.StatusOK, hit(h, "203.0.113.7:1", ""), "an IPv4 client is unaffected")
	require.Equal(t, "2001:db8:bad::/48", httpx.CoarsePrefix(net.ParseIP("2001:db8:bad:7::1")))
	require.Equal(t, "203.0.113.0/24", httpx.CoarsePrefix(net.ParseIP("203.0.113.7")))
}

func TestRateLimit_PerPrefixCapHolds(t *testing.T) {
	const maxVisitors = 64
	rl := httpx.NewRateLimiter(1, 1, nil, maxVisitors)
	h := rl.Middleware(okHandler())
	perPrefix := maxVisitors / 16 // 4

	// Distinct /64s inside one /48 get their own buckets only up to the cap.
	for i := range perPrefix {
		require.Equal(t, http.StatusOK, hit(h, fmt.Sprintf("[2001:db8:1:%x::1]:443", i), ""))
	}
	require.Equal(t, perPrefix, rl.Visitors())
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:ff::1]:443", ""),
		"over the cap the prefix is served from its overflow shard")
	require.Equal(t, perPrefix, rl.Visitors(), "a prefix at its cap adds no table entries")
	require.Equal(t, http.StatusTooManyRequests, hit(h, "[2001:db8:1:fe::1]:443", ""),
		"the overflow shard has one burst for the whole prefix")

	// IPv4: /24 is the coarse prefix.
	for i := range perPrefix {
		require.Equal(t, http.StatusOK, hit(h, fmt.Sprintf("198.51.100.%d:1", i), ""))
	}
	require.Equal(t, 2*perPrefix, rl.Visitors())
	require.Equal(t, http.StatusOK, hit(h, "198.51.100.200:1", ""))
	require.Equal(t, 2*perPrefix, rl.Visitors())
	require.Equal(t, http.StatusTooManyRequests, hit(h, "198.51.100.201:1", ""))

	// Overflow shards are bounded: hammering many prefixes never grows the
	// table past the cap or the shard map past its fixed size.
	for i := range 2000 {
		hit(h, fmt.Sprintf("[2001:db8:%x:1::1]:443", i), "")
	}
	require.LessOrEqual(t, rl.Visitors(), maxVisitors)
	require.LessOrEqual(t, rl.OverflowShards(), 256)
}

func TestRateLimit_PrefixReclaimsStaleEntriesBeforeOverflow(t *testing.T) {
	const maxVisitors = 64
	rl := httpx.NewRateLimiter(1, 1, nil, maxVisitors)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rl.SetClock(func() time.Time { return now })
	h := rl.Middleware(okHandler())
	perPrefix := maxVisitors / 16 // 4

	// Fill the prefix's allowance with entries that then go stale.
	for i := range perPrefix {
		require.Equal(t, http.StatusOK, hit(h, fmt.Sprintf("[2001:db8:1:%x::1]:443", i), ""))
	}
	require.Equal(t, perPrefix, rl.Visitors())
	now = now.Add(2 * time.Second) // past the eviction grace

	// A new /64 in the same prefix reclaims one of its own stale entries and
	// gets a real bucket: the table stays at the cap, and the overflow shard
	// is untouched, so a further newcomer is also admitted.
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:ff::1]:443", ""))
	require.Equal(t, perPrefix, rl.Visitors())
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:fe::1]:443", ""), "another stale entry is reclaimed too")
	require.Equal(t, http.StatusTooManyRequests, hit(h, "[2001:db8:1:fe::1]:444", ""), "its own bucket, one burst")

	// With every entry of the prefix fresh, newcomers fall back to overflow.
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:a::1]:443", ""))
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:b::1]:443", ""))
	require.Equal(t, perPrefix, rl.Visitors())
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:c::1]:443", ""), "served from the overflow shard")
	require.Equal(t, http.StatusTooManyRequests, hit(h, "[2001:db8:1:d::1]:443", ""), "the shard is exhausted")
	require.Equal(t, perPrefix, rl.Visitors(), "fresh entries are never evicted for a newcomer")
}

func TestRateLimit_IdleEntriesExpire(t *testing.T) {
	rl := httpx.NewRateLimiter(1, 1, nil, 1000)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rl.SetClock(func() time.Time { return now })
	h := rl.Middleware(okHandler())
	for i := range 20 {
		hit(h, fmt.Sprintf("203.0.%d.1:1", i), "")
	}
	require.Equal(t, 20, rl.Visitors())

	// Nine minutes later nothing has expired; a request keeps its entry alive.
	now = now.Add(9 * time.Minute)
	require.Equal(t, http.StatusOK, hit(h, "203.0.0.1:1", ""))
	require.Equal(t, 20, rl.Visitors())

	// Past ten minutes idle the untouched entries are dropped on the next
	// call, without the table having to be full; the refreshed one stays.
	now = now.Add(2 * time.Minute)
	require.Equal(t, http.StatusOK, hit(h, "198.51.100.1:1", ""))
	require.Equal(t, 2, rl.Visitors(), "203.0.0.1 (seen 2 minutes ago) and the newcomer")
	// The live entry is served from its own (refilled) bucket: no new table
	// entry is created for it.
	require.Equal(t, http.StatusOK, hit(h, "203.0.0.1:2", ""))
	require.Equal(t, 2, rl.Visitors(), "a live entry is reused, not re-created")

	// An expired visitor returns as a newcomer with a fresh bucket.
	require.Equal(t, http.StatusOK, hit(h, "203.0.5.1:1", ""))
	require.Equal(t, 3, rl.Visitors())
}

func TestRateLimit_EvictionNeverResetsThrottledBucket(t *testing.T) {
	// 0.1 rps, burst 1: a consumed bucket takes ten seconds to refill.
	rl := httpx.NewRateLimiter(0.1, 1, nil, 2)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rl.SetClock(func() time.Time { return now })
	h := rl.Middleware(okHandler())

	require.Equal(t, http.StatusOK, hit(h, "203.0.1.1:1", ""))
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.1.1:2", ""), "A is throttled")
	require.Equal(t, http.StatusOK, hit(h, "203.0.2.1:1", ""))
	require.Equal(t, 2, rl.Visitors())

	// Past the grace period but with neither bucket refilled: a newcomer is
	// served from overflow and evicts nobody, so A stays throttled.
	now = now.Add(3 * time.Second)
	require.Equal(t, http.StatusOK, hit(h, "203.0.3.1:1", ""))
	require.Equal(t, 2, rl.Visitors(), "a throttled bucket is never evicted")
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.1.1:3", ""), "A's limit was not reset")

	// Once A's bucket has fully refilled it is evictable again.
	now = now.Add(10 * time.Second)
	require.Equal(t, http.StatusOK, hit(h, "203.0.4.1:1", ""))
	require.Equal(t, 2, rl.Visitors())
	require.Equal(t, http.StatusOK, hit(h, "203.0.1.1:4", ""), "A returns as a newcomer with a full bucket, as it would have had anyway")
}

func TestRateLimit_ReclaimIsConstantTime(t *testing.T) {
	const maxVisitors = 64
	rl := httpx.NewRateLimiter(1, 1, nil, maxVisitors)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rl.SetClock(func() time.Time { return now })
	h := rl.Middleware(okHandler())
	perPrefix := maxVisitors / 16 // 4

	// 59 fresh entries from other prefixes, then the hostile prefix's four.
	for i := range 59 {
		hit(h, fmt.Sprintf("10.%d.%d.1:1", i/256, i%256), "")
	}
	for i := range perPrefix {
		hit(h, fmt.Sprintf("[2001:db8:1:%x::1]:443", i), "")
	}
	require.Equal(t, 59+perPrefix, rl.Visitors())
	walked := rl.Walked()

	// At the cap with every entry fresh: only the prefix's own oldest entry
	// is inspected, never the 59 others.
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:ff::1]:443", ""), "served from the prefix's overflow shard")
	require.Equal(t, 1, rl.Walked()-walked, "reclaim looks at the prefix's oldest entry only")

	// With the prefix's oldest entry refilled, reclaim takes it in one step.
	now = now.Add(2 * time.Second)
	for i := 1; i < perPrefix; i++ { // keep the younger three consumed and fresh
		hit(h, fmt.Sprintf("[2001:db8:1:%x::1]:443", i), "")
	}
	walked = rl.Walked()
	require.Equal(t, http.StatusOK, hit(h, "[2001:db8:1:fe::1]:443", ""))
	require.Equal(t, 1, rl.Walked()-walked)
	require.Equal(t, 59+perPrefix, rl.Visitors(), "one of the prefix's entries was reclaimed, not another prefix's")
}

func TestRateLimit_GlobalEvictionSkipsUnrefilledOldest(t *testing.T) {
	// 0.1 rps, burst 2. A spends both tokens (refills in 20s); B spends one
	// (refills in 10s). A was seen first, so it sits at the LRU head.
	rl := httpx.NewRateLimiter(0.1, 2, nil, 2)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rl.SetClock(func() time.Time { return now })
	h := rl.Middleware(okHandler())
	require.Equal(t, http.StatusOK, hit(h, "203.0.1.1:1", ""))
	require.Equal(t, http.StatusOK, hit(h, "203.0.1.1:2", ""))
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.1.1:3", ""), "A is throttled")
	now = now.Add(time.Second)
	require.Equal(t, http.StatusOK, hit(h, "203.0.2.1:1", ""))
	require.Equal(t, 2, rl.Visitors())

	// 12s on: both are past the grace; A has 1.2 tokens (not refilled), B is
	// full. An old throttled head must not shield the refilled entry behind
	// it: B is evicted for the newcomer, A stays and stays throttled.
	now = now.Add(12 * time.Second)
	require.Equal(t, http.StatusOK, hit(h, "203.0.3.1:1", ""))
	require.Equal(t, 2, rl.Visitors())
	require.True(t, rl.Tabled("203.0.3.1"), "the newcomer got a real table slot")
	require.False(t, rl.Tabled("203.0.2.1"), "the refilled entry behind the head was evicted")
	require.True(t, rl.Tabled("203.0.1.1"), "the throttled head was skipped, not evicted")
	require.Equal(t, http.StatusOK, hit(h, "203.0.1.1:4", ""), "A's one regained token")
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.1.1:5", ""), "A's limit was never reset")
}

func TestRateLimit_GlobalEvictionWalkIsBounded(t *testing.T) {
	// Forty old, throttled, unrefilled entries: the eviction walk inspects at
	// most 32 of them before giving up and serving the newcomer from overflow.
	rl := httpx.NewRateLimiter(0.1, 2, nil, 40)
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	rl.SetClock(func() time.Time { return now })
	h := rl.Middleware(okHandler())
	for i := range 40 {
		addr := fmt.Sprintf("10.%d.%d.1:1", i/256, i%256)
		hit(h, addr, "")
		hit(h, addr, "")
	}
	now = now.Add(5 * time.Second) // past the grace, nothing refilled
	walked := rl.Walked()
	require.Equal(t, http.StatusOK, hit(h, "198.51.100.1:1", ""), "served from overflow")
	require.LessOrEqual(t, rl.Walked()-walked, 32)
	require.Equal(t, 40, rl.Visitors())
	require.False(t, rl.Tabled("198.51.100.1"))
}
