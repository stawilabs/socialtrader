// Package obs provides lightweight production observability (Prometheus text + counters).
package obs

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics is a process-local metric registry (no external deps).
type Metrics struct {
	start time.Time

	httpRequests   sync.Map // key method path status -> *uint64
	httpDurationNs atomic.Uint64
	httpDurationN  atomic.Uint64

	chainRPCErrors atomic.Uint64
	bookReads      atomic.Uint64
	bookReadErrors atomic.Uint64
	prepareOK      atomic.Uint64
	prepareErr     atomic.Uint64
	rateLimited    atomic.Uint64
	solvencyOK     atomic.Uint64
	solvencyFail   atomic.Uint64
}

func New() *Metrics {
	return &Metrics{start: time.Now().UTC()}
}

func (m *Metrics) IncHTTP(method, path string, status int, d time.Duration) {
	key := fmt.Sprintf("%s|%s|%d", method, path, status)
	v, _ := m.httpRequests.LoadOrStore(key, new(uint64))
	atomic.AddUint64(v.(*uint64), 1)
	m.httpDurationNs.Add(uint64(d.Nanoseconds()))
	m.httpDurationN.Add(1)
}

func (m *Metrics) IncChainRPCError() { m.chainRPCErrors.Add(1) }
func (m *Metrics) IncBookRead()      { m.bookReads.Add(1) }
func (m *Metrics) IncBookReadError() { m.bookReadErrors.Add(1) }
func (m *Metrics) IncPrepareOK()     { m.prepareOK.Add(1) }
func (m *Metrics) IncPrepareErr()    { m.prepareErr.Add(1) }
func (m *Metrics) IncRateLimited()   { m.rateLimited.Add(1) }
func (m *Metrics) IncSolvencyOK()    { m.solvencyOK.Add(1) }
func (m *Metrics) IncSolvencyFail()  { m.solvencyFail.Add(1) }

func (m *Metrics) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		var b strings.Builder
		fmt.Fprintf(&b, "# HELP socialtrader_up Always 1 if process is serving metrics\n")
		fmt.Fprintf(&b, "# TYPE socialtrader_up gauge\n")
		fmt.Fprintf(&b, "socialtrader_up 1\n")
		fmt.Fprintf(&b, "# HELP socialtrader_uptime_seconds Process uptime\n")
		fmt.Fprintf(&b, "# TYPE socialtrader_uptime_seconds gauge\n")
		fmt.Fprintf(&b, "socialtrader_uptime_seconds %.0f\n", time.Since(m.start).Seconds())

		fmt.Fprintf(&b, "# HELP socialtrader_http_requests_total HTTP requests\n")
		fmt.Fprintf(&b, "# TYPE socialtrader_http_requests_total counter\n")
		m.httpRequests.Range(func(k, v any) bool {
			parts := strings.SplitN(k.(string), "|", 3)
			if len(parts) != 3 {
				return true
			}
			fmt.Fprintf(&b, "socialtrader_http_requests_total{method=%q,path=%q,status=%q} %d\n",
				parts[0], parts[1], parts[2], atomic.LoadUint64(v.(*uint64)))
			return true
		})

		n := m.httpDurationN.Load()
		avgMs := 0.0
		if n > 0 {
			avgMs = float64(m.httpDurationNs.Load()) / float64(n) / 1e6
		}
		fmt.Fprintf(&b, "# HELP socialtrader_http_duration_ms_avg Average request duration\n")
		fmt.Fprintf(&b, "# TYPE socialtrader_http_duration_ms_avg gauge\n")
		fmt.Fprintf(&b, "socialtrader_http_duration_ms_avg %.3f\n", avgMs)

		writeCounter(&b, "socialtrader_chain_rpc_errors_total", m.chainRPCErrors.Load())
		writeCounter(&b, "socialtrader_book_reads_total", m.bookReads.Load())
		writeCounter(&b, "socialtrader_book_read_errors_total", m.bookReadErrors.Load())
		writeCounter(&b, "socialtrader_prepare_ok_total", m.prepareOK.Load())
		writeCounter(&b, "socialtrader_prepare_err_total", m.prepareErr.Load())
		writeCounter(&b, "socialtrader_rate_limited_total", m.rateLimited.Load())
		writeCounter(&b, "socialtrader_solvency_ok_total", m.solvencyOK.Load())
		writeCounter(&b, "socialtrader_solvency_fail_total", m.solvencyFail.Load())

		_, _ = w.Write([]byte(b.String()))
	}
}

func writeCounter(b *strings.Builder, name string, v uint64) {
	fmt.Fprintf(b, "# HELP %s counter\n# TYPE %s counter\n%s %d\n", name, name, name, v)
}

// Middleware instruments requests and enforces max body size.
func Middleware(m *Metrics, maxBody int64, next http.Handler) http.Handler {
	if maxBody <= 0 {
		maxBody = 1 << 20 // 1 MiB
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}
		rw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(rw, r)
		path := r.URL.Path
		// collapse long portfolio addresses for cardinality
		if strings.HasPrefix(path, "/v1/portfolio/") {
			path = "/v1/portfolio/{address}"
		}
		if strings.HasPrefix(path, "/v1/markets/") && strings.HasSuffix(path, "/book") {
			path = "/v1/markets/{id}/book"
		}
		if strings.HasPrefix(path, "/v1/markets/") && !strings.Contains(path[len("/v1/markets/"):], "/") {
			path = "/v1/markets/{id}"
		}
		if strings.HasPrefix(path, "/v1/profiles/") {
			path = "/v1/profiles/{id}"
		}
		m.IncHTTP(r.Method, path, rw.status, time.Since(start))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}
