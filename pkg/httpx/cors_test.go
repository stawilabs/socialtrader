package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stawilabs/socialtrader/pkg/httpx"
)

func serveCORS(t *testing.T, allowed []string, origin, method string) *httptest.ResponseRecorder {
	t.Helper()
	called := false
	h := httpx.NewCORS(allowed)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusTeapot)
	}))
	req := httptest.NewRequest(method, "/v1/agent", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if method == http.MethodOptions {
		require.False(t, called, "preflight is answered by the middleware")
	} else {
		require.True(t, called, "non-preflight requests reach the handler whatever the origin")
	}
	return rec
}

func TestCORS_ReflectsOnlyListedOrigin(t *testing.T) {
	allowed := []string{"https://app.stawi.org", "https://chat.stawi.org"}
	tests := []struct {
		name   string
		origin string
		want   string
	}{
		{"listed", "https://app.stawi.org", "https://app.stawi.org"},
		{"second listed", "https://chat.stawi.org", "https://chat.stawi.org"},
		{"unlisted", "https://evil.example", ""},
		{"prefix match is not a match", "https://app.stawi.org.evil.example", ""},
		{"scheme matters", "http://app.stawi.org", ""},
		{"case matters", "https://APP.stawi.org", ""},
		{"no origin", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveCORS(t, allowed, tc.origin, http.MethodGet)
			require.Equal(t, tc.want, rec.Header().Get("Access-Control-Allow-Origin"))
			if tc.want != "" {
				require.Equal(t, "Origin", rec.Header().Get("Vary"))
			}
		})
	}
}

func TestCORS_WildcardOnlyWhenAlone(t *testing.T) {
	rec := serveCORS(t, []string{"*"}, "https://anyone.example", http.MethodGet)
	require.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))

	rec = serveCORS(t, []string{"*", "https://app.stawi.org"}, "https://anyone.example", http.MethodGet)
	require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), "a wildcard mixed into a list is ignored")
	rec = serveCORS(t, []string{"*", "https://app.stawi.org"}, "https://app.stawi.org", http.MethodGet)
	require.Equal(t, "https://app.stawi.org", rec.Header().Get("Access-Control-Allow-Origin"))

	rec = serveCORS(t, nil, "https://anyone.example", http.MethodGet)
	require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), "an empty allowlist allows nobody")
}

func TestCORS_PreflightForListedOriginOnly(t *testing.T) {
	rec := serveCORS(t, []string{"https://app.stawi.org"}, "https://app.stawi.org", http.MethodOptions)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Contains(t, rec.Header().Get("Access-Control-Allow-Headers"), "Authorization")
	require.Contains(t, rec.Header().Get("Access-Control-Allow-Headers"), "Connect-Protocol-Version")
	require.Contains(t, rec.Header().Get("Access-Control-Allow-Methods"), "POST")

	rec = serveCORS(t, []string{"https://app.stawi.org"}, "https://evil.example", http.MethodOptions)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
}
