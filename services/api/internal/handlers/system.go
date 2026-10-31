package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/stawilabs/socialtrader/services/api/internal/flags"
)

// SystemDeps is the minimal runtime status the API needs for LP-1.0.
type SystemDeps struct {
	ChainID        int64
	IndexerHead    uint64
	ChainHead      uint64
	MatchingPaused bool
	Version        string
	AddressesHash  string
	Markets        []string
	Flags          *flags.Store
	StartedAt      time.Time
	// ReadyFunc returns nil if process can serve traffic.
	ReadyFunc func() error
	// HeadProvider optionally supplies live chain/indexer heads (overrides static fields).
	HeadProvider func() (chainHead, indexerHead uint64)
}

type apiError struct {
	Error     string `json:"error"`
	Feature   string `json:"feature,omitempty"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// NewMux builds the LP-1.0 HTTP surface (live + stub extension routes).
func NewMux(deps SystemDeps) *http.ServeMux {
	if deps.Flags == nil {
		deps.Flags = flags.NewStore(flags.Default())
	}
	if deps.Version == "" {
		deps.Version = "lp-1.0.0-dev"
	}
	if deps.Markets == nil {
		deps.Markets = []string{"S_USDC"}
	}
	if deps.ReadyFunc == nil {
		deps.ReadyFunc = func() error { return nil }
	}
	if deps.StartedAt.IsZero() {
		deps.StartedAt = time.Now().UTC()
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if err := deps.ReadyFunc(); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"status": "not_ready",
				"error":  err.Error(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	mux.HandleFunc("GET /v1/system/status", func(w http.ResponseWriter, _ *http.Request) {
		f := deps.Flags.Get()
		chainH, idxH := deps.ChainHead, deps.IndexerHead
		if deps.HeadProvider != nil {
			chainH, idxH = deps.HeadProvider()
		}
		degraded := chainH > 0 && idxH+10 < chainH
		writeJSON(w, http.StatusOK, map[string]any{
			"chain_id":         deps.ChainID,
			"indexer_head":     idxH,
			"chain_head":       chainH,
			"metrics_degraded": degraded || f.MaintenanceMode,
			"matching_paused":  deps.MatchingPaused,
			"version":          deps.Version,
			"uptime_seconds":   int64(time.Since(deps.StartedAt).Seconds()),
		})
	})

	mux.HandleFunc("GET /v1/system/flags", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, deps.Flags.Get().Map())
	})

	mux.HandleFunc("GET /v1/system/capabilities", func(w http.ResponseWriter, _ *http.Request) {
		f := deps.Flags.Get()
		writeJSON(w, http.StatusOK, map[string]any{
			"api_version":    "v1",
			"chain_id":       deps.ChainID,
			"markets":        deps.Markets,
			"features":       f.Map(),
			"addresses_hash": deps.AddressesHash,
		})
	})

	// Extension stubs — social feed/copy remain gated; leaderboard/profiles registered separately.
	mux.HandleFunc("GET /v1/social/feed", featureDisabled("social"))
	mux.HandleFunc("GET /v1/copy/strategies", featureDisabled("copy"))
	mux.HandleFunc("GET /v1/referrals/me", featureDisabled("referrals"))

	return mux
}

func featureDisabled(feature string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotImplemented, apiError{
			Error:   "FEATURE_DISABLED",
			Feature: feature,
			Message: "Coming soon",
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
