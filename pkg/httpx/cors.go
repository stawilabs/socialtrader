// Package httpx holds the edge middleware the service mounts in front of
// its mux: an exact-match CORS allowlist and a proxy-aware rate limiter.
package httpx

import (
	"net/http"
	"strings"
)

const (
	allowHeaders = "Authorization, Content-Type, Connect-Protocol-Version, Connect-Timeout-Ms, " +
		"X-Tenant-Id, X-Partition-Id, X-Access-Id"
	allowMethods = "GET, POST, OPTIONS"
	exposeHeader = "Connect-Protocol-Version"
	maxAge       = "600"
)

// NewCORS returns middleware that reflects an Origin only when it is in the
// allowlist exactly (scheme, host and case). "*" allows every origin only
// when it is the whole list; mixed into a list it is ignored. An unlisted
// origin gets no Access-Control-Allow-Origin header at all, and its
// preflight is refused.
func NewCORS(allowed []string) func(http.Handler) http.Handler {
	wildcard := len(allowed) == 1 && strings.TrimSpace(allowed[0]) == "*"
	set := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		o = strings.TrimSpace(o)
		if o != "" && o != "*" {
			set[o] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			allow := ""
			switch {
			case origin == "":
			case wildcard:
				allow = "*"
			case set[origin]:
				allow = origin
			}
			if allow != "" {
				h := w.Header()
				h.Set("Access-Control-Allow-Origin", allow)
				h.Add("Vary", "Origin")
				h.Set("Access-Control-Allow-Headers", allowHeaders)
				h.Set("Access-Control-Allow-Methods", allowMethods)
				h.Set("Access-Control-Expose-Headers", exposeHeader)
				h.Set("Access-Control-Max-Age", maxAge)
			}
			if r.Method == http.MethodOptions {
				if allow == "" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
