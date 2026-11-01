package httpx_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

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
	rl := httpx.NewRateLimiter(1, 1, nil, 3)
	h := rl.Middleware(okHandler())
	for _, ip := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
		require.Equal(t, http.StatusOK, hit(h, ip+":1", ""))
	}
	require.Equal(t, 3, rl.Visitors())
	// The first visitor is the least recently seen and gets evicted when a
	// fourth arrives; the map never grows past maxVisitors.
	require.Equal(t, http.StatusOK, hit(h, "203.0.113.4:1", ""))
	require.Equal(t, 3, rl.Visitors())
	require.Equal(t, http.StatusOK, hit(h, "203.0.113.1:1", ""), "an evicted visitor starts with a fresh bucket")
	require.Equal(t, 3, rl.Visitors())
	require.Equal(t, http.StatusTooManyRequests, hit(h, "203.0.113.1:2", ""))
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
