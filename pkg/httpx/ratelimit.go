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

// RateLimiter is a per-client token bucket keyed on the peer address, or on
// the client behind trusted proxies, with a bounded visitor table.
type RateLimiter struct {
	rps         rate.Limit
	burst       int
	trusted     []*net.IPNet
	maxVisitors int

	mu       sync.Mutex
	visitors map[string]*list.Element
	order    *list.List // least recently seen at the front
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
		visitors: map[string]*list.Element{}, order: list.New(), now: time.Now,
	}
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
// trusted proxy (so a client cannot prepend hops to pick its own key). With
// every hop trusted the left-most is used; with no usable hop, the proxy.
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
		return peer.String()
	}
	var hops []net.IP
	for _, raw := range strings.Split(r.Header.Get("X-Forwarded-For"), ",") {
		if ip := net.ParseIP(strings.TrimSpace(raw)); ip != nil {
			hops = append(hops, ip)
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		if !l.isTrusted(hops[i]) {
			return hops[i].String()
		}
	}
	if len(hops) > 0 {
		return hops[0].String()
	}
	return peer.String()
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
		for len(l.visitors) >= l.maxVisitors {
			oldest := l.order.Front()
			if oldest == nil {
				break
			}
			delete(l.visitors, oldest.Value.(*visitor).key)
			l.order.Remove(oldest)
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
