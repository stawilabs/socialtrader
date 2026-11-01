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

// maxEvictionWalk bounds how many LRU entries one global eviction inspects.
const maxEvictionWalk = 32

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
	// prefixes holds, per coarse prefix, that prefix's own LRU of tabled
	// entries, so a reclaim inspects one element rather than the table.
	prefixes map[string]*list.List
	// overflow serves clients the table will not take (full, or their prefix
	// at its cap): one bucket per shard, sharded by coarse prefix.
	overflow [overflowShards]*rate.Limiter
	now      func() time.Time
	// walked counts elements inspected by eviction and reclaim (tests pin
	// the constant-time bound with it).
	walked int
}

type visitor struct {
	key     string
	prefix  string
	limiter *rate.Limiter
	seen    time.Time
	// pel is the entry's element in its prefix's LRU.
	pel *list.Element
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
		visitors: map[string]*list.Element{}, order: list.New(), prefixes: map[string]*list.List{}, now: time.Now,
	}
}

// Tabled reports whether key currently holds a table entry (tests).
func (l *RateLimiter) Tabled(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.visitors[key]
	return ok
}

// Walked is the number of table elements eviction and reclaim have inspected.
func (l *RateLimiter) Walked() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.walked
}

// evictable reports whether an entry may leave the table: only a bucket that
// has fully refilled, so eviction can never reset a limit. (A refilled bucket
// is exactly what a newcomer would get anyway.)
func (l *RateLimiter) evictable(v *visitor, now time.Time) bool {
	l.walked++
	return now.Sub(v.seen) >= evictionGrace && v.limiter.TokensAt(now) >= float64(l.burst)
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
		if l.prefixCount(prefix) >= l.prefixCap() && !l.reclaimStale(prefix, now) {
			// One coarse prefix may not fill the table: at its cap, with
			// every entry of its own fresh, it is served from its overflow
			// shard.
			return l.overflowFor(prefix).AllowN(now, 1)
		}
		// Evict the least recently seen evictable entry. An old entry whose
		// bucket has not refilled is skipped, not evicted (eviction never
		// resets a limit) and does not shield the entries behind it; the walk
		// stops at the first entry within the grace window (everything after
		// it is fresher) or after maxEvictionWalk inspections.
		if len(l.visitors) >= l.maxVisitors {
			inspected := 0
			for el := l.order.Front(); el != nil && inspected < maxEvictionWalk; {
				next := el.Next()
				v := el.Value.(*visitor)
				if now.Sub(v.seen) < evictionGrace {
					break
				}
				inspected++
				if l.evictable(v, now) {
					l.remove(el)
					break
				}
				el = next
			}
		}
		if len(l.visitors) >= l.maxVisitors {
			// The cap is a hard invariant: with nothing evictable the
			// newcomer draws from its prefix's overflow shard.
			return l.overflowFor(prefix).AllowN(now, 1)
		}
		v := &visitor{key: key, prefix: prefix, limiter: rate.NewLimiter(l.rps, l.burst), seen: now}
		el = l.order.PushBack(v)
		l.visitors[key] = el
		pl := l.prefixes[prefix]
		if pl == nil {
			pl = list.New()
			l.prefixes[prefix] = pl
		}
		v.pel = pl.PushBack(el)
	} else {
		v := el.Value.(*visitor)
		v.seen = now
		l.order.MoveToBack(el)
		l.prefixes[v.prefix].MoveToBack(v.pel)
	}
	// Buckets refill on the limiter's clock, so it is the one source of time.
	return el.Value.(*visitor).limiter.AllowN(now, 1)
}

// expireIdle drops entries idle for longer than idleExpiry from the front of
// the LRU; amortised, since the front is always the least recently seen. An
// idle entry whose bucket is somehow not refilled (rate zero) is kept.
func (l *RateLimiter) expireIdle(now time.Time) {
	for {
		oldest := l.order.Front()
		if oldest == nil {
			return
		}
		v := oldest.Value.(*visitor)
		if now.Sub(v.seen) < idleExpiry || !l.evictable(v, now) {
			return
		}
		l.remove(oldest)
	}
}

// prefixCount is how many tabled entries a coarse prefix holds.
func (l *RateLimiter) prefixCount(prefix string) int {
	if pl := l.prefixes[prefix]; pl != nil {
		return pl.Len()
	}
	return 0
}

// reclaimStale frees the prefix's least recently seen entry if it is
// evictable; O(1), since each prefix keeps its own LRU. It reports whether a
// slot was freed.
func (l *RateLimiter) reclaimStale(prefix string, now time.Time) bool {
	pl := l.prefixes[prefix]
	if pl == nil || pl.Front() == nil {
		return false
	}
	oldest := pl.Front().Value.(*list.Element)
	if !l.evictable(oldest.Value.(*visitor), now) {
		return false
	}
	l.remove(oldest)
	return true
}

// remove drops a tabled visitor from the table and its prefix's LRU.
func (l *RateLimiter) remove(el *list.Element) {
	v := el.Value.(*visitor)
	delete(l.visitors, v.key)
	l.order.Remove(el)
	if pl := l.prefixes[v.prefix]; pl != nil {
		pl.Remove(v.pel)
		if pl.Len() == 0 {
			delete(l.prefixes, v.prefix)
		}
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
