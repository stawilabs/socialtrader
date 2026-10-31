package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/stawilabs/socialtrader/services/api/internal/indexer"
	"github.com/stawilabs/socialtrader/services/api/internal/platform"
)

// SocialDeps wires leaderboard + profiles (LP-1 trust surface).
type SocialDeps struct {
	Index   *indexer.FillIndex
	Profile platform.ProfilePort
}

func RegisterSocialRoutes(mux *http.ServeMux, deps SocialDeps) {
	if deps.Profile == nil {
		deps.Profile = platform.NewMemoryProfileStore()
	}

	mux.HandleFunc("GET /v1/leaderboard", func(w http.ResponseWriter, r *http.Request) {
		if deps.Index == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"traders":            []any{},
				"verification_note":  "indexer not configured",
				"as_of_indexer_head": 0,
			})
			return
		}
		limit := 20
		traders := deps.Index.Leaderboard(limit)
		writeJSON(w, http.StatusOK, map[string]any{
			"traders":            traders,
			"as_of_indexer_head": deps.Index.Head(),
			"formula_version":    "lp1-fillcount-v1",
			"note":               "Ranks derived from on-chain OrderMatched fills. Green Verified only when verification_tier=finalized.",
		})
	})

	mux.HandleFunc("GET /v1/fills/recent", func(w http.ResponseWriter, r *http.Request) {
		if deps.Index == nil {
			writeJSON(w, http.StatusOK, map[string]any{"fills": []any{}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"fills":              deps.Index.RecentFills(50),
			"as_of_indexer_head": deps.Index.Head(),
		})
	})

	mux.HandleFunc("GET /v1/profiles/{wallet}", func(w http.ResponseWriter, r *http.Request) {
		wallet := r.PathValue("wallet")
		if !strings.HasPrefix(wallet, "0x") || len(wallet) != 42 {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "invalid wallet"})
			return
		}
		p, err := deps.Profile.GetByWallet(r.Context(), wallet)
		if err != nil {
			if errors.Is(err, platform.ErrNotFound) {
				// Auto-skeleton for any wallet so UI can show address-bound identity
				writeJSON(w, http.StatusOK, map[string]any{
					"wallet":       strings.ToLower(wallet),
					"handle":       "",
					"display_name": shortAddr(wallet),
					"bio":          "",
					"verified":     false,
					"source":       "skeleton",
				})
				return
			}
			writeJSON(w, http.StatusInternalServerError, apiError{Error: "INTERNAL", Message: "profile error"})
			return
		}
		writeJSON(w, http.StatusOK, p)
	})

	mux.HandleFunc("POST /v1/profiles", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Wallet      string `json:"wallet"`
			Handle      string `json:"handle"`
			DisplayName string `json:"display_name"`
			Bio         string `json:"bio"`
			AvatarURL   string `json:"avatar_url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "invalid json"})
			return
		}
		if !strings.HasPrefix(body.Wallet, "0x") || len(body.Wallet) != 42 {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "wallet required"})
			return
		}
		handle := strings.TrimSpace(body.Handle)
		if handle != "" && !validHandle(handle) {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "handle must be 3-24 alnum/_/-"})
			return
		}
		p := &platform.Profile{
			Wallet:      body.Wallet,
			Handle:      handle,
			DisplayName: strings.TrimSpace(body.DisplayName),
			Bio:         strings.TrimSpace(body.Bio),
			AvatarURL:   strings.TrimSpace(body.AvatarURL),
			CreatedAt:   time.Now().UTC(),
		}
		if p.DisplayName == "" {
			p.DisplayName = shortAddr(body.Wallet)
		}
		if err := deps.Profile.UpsertLocalCache(r.Context(), p); err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError{Error: "INTERNAL", Message: "upsert failed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "profile": p})
	})
}

func shortAddr(a string) string {
	if len(a) < 10 {
		return a
	}
	return a[:6] + "…" + a[len(a)-4:]
}

func validHandle(h string) bool {
	if len(h) < 3 || len(h) > 24 {
		return false
	}
	for _, c := range h {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}
