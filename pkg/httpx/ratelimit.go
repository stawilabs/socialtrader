package httpx

import (
	"container/list"
	"fmt"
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
	// overflow serves newcomers while the table is full of recently seen
	// visitors: they share one bucket instead of each minting a fresh burst.
	overflow *rate.Limiter
	now      func() time.Time
}

type visitor struct {
	key     string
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
		visitors: map[string]*list.Element{}, order: list.New(),
		overflow: rate.NewLimiter(rate.Limit(rps), burst), now: time.Now,
	}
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
	el, ok := l.visitors[key]
	if !ok {
		// Evict the least recently seen, but never a visitor seen within the
		// grace period: churned addresses may fill the table, they may not
		// reset an active (possibly throttled) bucket.
		for len(l.visitors) >= l.maxVisitors {
			oldest := l.order.Front()
			if oldest == nil || now.Sub(oldest.Value.(*visitor).seen) < evictionGrace {
				break
			}
			delete(l.visitors, oldest.Value.(*visitor).key)
			l.order.Remove(oldest)
		}
		if len(l.visitors) >= l.maxVisitors {
			// The cap is a hard invariant: with nothing evictable the
			// newcomer draws from the shared overflow bucket.
			return l.overflow.Allow()
		}
		el = l.order.PushBack(&visitor{key: key, limiter: rate.NewLimiter(l.rps, l.burst), seen: now})
		l.visitors[key] = el
	} else {
		el.Value.(*visitor).seen = now
		l.order.MoveToBack(el)
	}
	return el.Value.(*visitor).limiter.Allow()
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
