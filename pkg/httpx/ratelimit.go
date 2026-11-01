package httpx

import (
	"container/list"
	"fmt"
	"hash/fnv"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// evictionGrace protects a visitor seen this recently from eviction, so a
// flood of new addresses cannot churn a throttled bucket out of the table.
const evictionGrace = time.Second

// idleExpiry is how long an untouched entry stays in the table; expired
// entries are dropped on every call, so the table empties over time rather
// than only when it is full.
const idleExpiry = 10 * time.Minute

const (
	// overflowShards is the fixed number of overflow buckets, chosen by a hash
	// of the client's coarse prefix, so overflow state is bounded and one
	// hostile prefix cannot starve every other overflowing client.
	overflowShards = 256
	// prefixCapDivisor bounds how much of the table one coarse prefix (/24
	// IPv4, /48 IPv6) may hold: maxVisitors/prefixCapDivisor keys; beyond it
	// the prefix is served from its overflow shard.
	prefixCapDivisor = 16
)

// RateLimiter is a per-client token bucket keyed on the peer address (IPv4)
// or its /64 prefix (IPv6), or on the client behind trusted proxies, with a
// bounded visitor table.
type RateLimiter struct {
	rps         rate.Limit
	burst       int
	trusted     []*net.IPNet
	maxVisitors int

	mu       sync.Mutex
	visitors map[string]*list.Element
	order    *list.List // least recently seen at the front
	// perPrefix counts tabled keys per coarse prefix.
	perPrefix map[string]int
	// overflow serves clients the table will not take (full, or their prefix
	// at its cap): one bucket per shard, sharded by coarse prefix.
	overflow [overflowShards]*rate.Limiter
	now      func() time.Time
}

type visitor struct {
	key     string
	prefix  string
	limiter *rate.Limiter
	seen    time.Time
}

// NewRateLimiter creates a limiter allowing rps requests per second with the
// given burst per client. trusted are the proxies whose X-Forwarded-For is
// believed; maxVisitors bounds the table (least recently seen are evicted).
func NewRateLimiter(rps float64, burst int, trusted []*net.IPNet, maxVisitors int) *RateLimiter {
	if burst <= 0 {
		burst = 1
	}
	if maxVisitors <= 0 {
		maxVisitors = 10_000
	}
	return &RateLimiter{
		rps: rate.Limit(rps), burst: burst, trusted: trusted, maxVisitors: maxVisitors,
		visitors: map[string]*list.Element{}, order: list.New(), perPrefix: map[string]int{}, now: time.Now,
	}
}

// OverflowShards is the fixed number of overflow buckets.
func (l *RateLimiter) OverflowShards() int { return overflowShards }

// prefixCap is how many table entries one coarse prefix may hold.
func (l *RateLimiter) prefixCap() int {
	if c := l.maxVisitors / prefixCapDivisor; c > 0 {
		return c
	}
	return 1
}

// overflowFor returns the overflow bucket of a coarse prefix.
func (l *RateLimiter) overflowFor(prefix string) *rate.Limiter {
	h := fnv.New32a()
	_, _ = h.Write([]byte(prefix))
	idx := h.Sum32() % overflowShards
	if l.overflow[idx] == nil {
		l.overflow[idx] = rate.NewLimiter(l.rps, l.burst)
	}
	return l.overflow[idx]
}

// SetClock replaces the clock (tests).
func (l *RateLimiter) SetClock(now func() time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// Middleware refuses requests over the limit with 429.
func (l *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(l.KeyFor(r)) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Visitors is the current table size.
func (l *RateLimiter) Visitors() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.visitors)
}

// KeyFor is the client key: the RemoteAddr host unless it is a trusted
// proxy, then the right-most X-Forwarded-For hop that is not itself a
// trusted proxy (so a client cannot prepend hops to pick its own key). Every
// header line is read, in order, so a second line cannot bypass the walk.
// With every hop trusted the left-most is used; with no usable hop, the
// proxy. IPv6 clients are keyed by their /64, IPv4 by the full address.
func (l *RateLimiter) KeyFor(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(strings.Trim(host, "[]"))
	if peer == nil {
		return host
	}
	if !l.isTrusted(peer) {
		return clientKey(peer)
	}
	var hops []net.IP
	for _, raw := range strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",") {
		if ip := net.ParseIP(strings.TrimSpace(raw)); ip != nil {
			hops = append(hops, ip)
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		if !l.isTrusted(hops[i]) {
			return clientKey(hops[i])
		}
	}
	if len(hops) > 0 {
		return clientKey(hops[0])
	}
	return clientKey(peer)
}

// clientKey is the full address for IPv4 and the /64 prefix for IPv6, the
// smallest allocation a single subscriber usually holds.
func clientKey(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	masked := ip.Mask(net.CIDRMask(64, 128))
	return (&net.IPNet{IP: masked, Mask: net.CIDRMask(64, 128)}).String()
}

// CoarsePrefix is the allocation a hostile party plausibly controls as a
// whole: /24 for IPv4, /48 for IPv6. Table caps and overflow shards are per
// coarse prefix. A key that is not an address is its own prefix.
func CoarsePrefix(ip net.IP) string {
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return (&net.IPNet{IP: v4.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}).String()
	}
	return (&net.IPNet{IP: ip.Mask(net.CIDRMask(48, 128)), Mask: net.CIDRMask(48, 128)}).String()
}

// coarsePrefixOfKey derives the coarse prefix from a client key.
func coarsePrefixOfKey(key string) string {
	host := key
	if i := strings.Index(key, "/"); i >= 0 {
		host = key[:i]
	}
	if ip := net.ParseIP(host); ip != nil {
		return CoarsePrefix(ip)
	}
	return key
}

func (l *RateLimiter) isTrusted(ip net.IP) bool {
	for _, n := range l.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (l *RateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.expireIdle(now)
	el, ok := l.visitors[key]
	if !ok {
		prefix := coarsePrefixOfKey(key)
		if l.perPrefix[prefix] >= l.prefixCap() && !l.reclaimStale(prefix, now) {
			// One coarse prefix may not fill the table: at its cap, with
			// every entry of its own fresh, it is served from its overflow
			// shard.
			return l.overflowFor(prefix).AllowN(now, 1)
		}
		// Evict the least recently seen, but never a visitor seen within the
		// grace period: churned addresses may fill the table, they may not
		// reset an active (possibly throttled) bucket.
		for len(l.visitors) >= l.maxVisitors {
			oldest := l.order.Front()
			if oldest == nil || now.Sub(oldest.Value.(*visitor).seen) < evictionGrace {
				break
			}
			l.remove(oldest)
		}
		if len(l.visitors) >= l.maxVisitors {
			// The cap is a hard invariant: with nothing evictable the
			// newcomer draws from its prefix's overflow shard.
			return l.overflowFor(prefix).AllowN(now, 1)
		}
		el = l.order.PushBack(&visitor{key: key, prefix: prefix, limiter: rate.NewLimiter(l.rps, l.burst), seen: now})
		l.visitors[key] = el
		l.perPrefix[prefix]++
	} else {
		el.Value.(*visitor).seen = now
		l.order.MoveToBack(el)
	}
	// Buckets refill on the limiter's clock, so it is the one source of time.
	return el.Value.(*visitor).limiter.AllowN(now, 1)
}

// expireIdle drops entries idle for longer than idleExpiry from the front of
// the LRU; amortised, since the front is always the least recently seen.
func (l *RateLimiter) expireIdle(now time.Time) {
	for {
		oldest := l.order.Front()
		if oldest == nil || now.Sub(oldest.Value.(*visitor).seen) < idleExpiry {
			return
		}
		l.remove(oldest)
	}
}

// reclaimStale frees one of prefix's own entries that is past the eviction
// grace, walking the bounded LRU from the least recently seen. It reports
// whether a slot was freed.
func (l *RateLimiter) reclaimStale(prefix string, now time.Time) bool {
	for el := l.order.Front(); el != nil; el = el.Next() {
		v := el.Value.(*visitor)
		if now.Sub(v.seen) < evictionGrace {
			// Entries are ordered by last-seen, so nothing beyond is stale.
			return false
		}
		if v.prefix == prefix {
			l.remove(el)
			return true
		}
	}
	return false
}

// remove drops a tabled visitor and its prefix count.
func (l *RateLimiter) remove(el *list.Element) {
	v := el.Value.(*visitor)
	delete(l.visitors, v.key)
	l.order.Remove(el)
	if l.perPrefix[v.prefix]--; l.perPrefix[v.prefix] <= 0 {
		delete(l.perPrefix, v.prefix)
	}
}

// ParseCIDRs parses a comma-separated CIDR list; blanks are skipped.
func ParseCIDRs(raw string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		_, n, err := net.ParseCIDR(part)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy cidr %q: %w", part, err)
		}
		out = append(out, n)
	}
	return out, nil
}
