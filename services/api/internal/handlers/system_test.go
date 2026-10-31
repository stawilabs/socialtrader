package handlers_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stawilabs/socialtrader/services/api/internal/flags"
	"github.com/stawilabs/socialtrader/services/api/internal/handlers"
	"github.com/stretchr/testify/require"
)

func newTestMux(t *testing.T, deps handlers.SystemDeps) http.Handler {
	t.Helper()
	if deps.Flags == nil {
		deps.Flags = flags.NewStore(flags.Default())
	}
	deps.ChainID = 146
	return handlers.NewMux(deps)
}

func TestHealthz_OK(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "ok", body["status"])
}

func TestReadyz_NotReady(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{
		ReadyFunc: func() error { return errors.New("db down") },
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestReadyz_Ready(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestSystemStatus_DegradedWhenIndexerLags(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{
		ChainHead:   1000,
		IndexerHead: 900,
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/system/status", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, true, body["metrics_degraded"])
}

func TestSystemStatus_NotDegradedWhenNearHead(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{
		ChainHead:   1000,
		IndexerHead: 995,
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/system/status", nil))
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, false, body["metrics_degraded"])
}

func TestFlags_DefaultLP1(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/system/flags", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]bool
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.True(t, body["trading"])
	require.False(t, body["social"])
	require.False(t, body["copy"])
}

func TestCapabilities_IncludesMarkets(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{AddressesHash: "abc"})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/system/capabilities", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "v1", body["api_version"])
	require.Equal(t, "abc", body["addresses_hash"])
	markets, ok := body["markets"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, markets)
}

func TestSocialStub_FeatureDisabled(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/social/feed", nil))
	require.Equal(t, http.StatusNotImplemented, rec.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "FEATURE_DISABLED", body["error"])
	require.Equal(t, "social", body["feature"])
}

func TestCopyStub_FeatureDisabled(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/copy/strategies", nil))
	require.Equal(t, http.StatusNotImplemented, rec.Code)
}

func TestReferralsStub_FeatureDisabled(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/referrals/me", nil))
	require.Equal(t, http.StatusNotImplemented, rec.Code)
}

func TestMethodNotAllowed_Healthz(t *testing.T) {
	mux := newTestMux(t, handlers.SystemDeps{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	// Go 1.22 ServeMux returns 405 for method mismatch
	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}
