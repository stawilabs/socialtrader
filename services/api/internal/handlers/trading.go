package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/stawilabs/socialtrader/services/api/internal/business"
	"github.com/stawilabs/socialtrader/services/api/internal/chain"
	"github.com/stawilabs/socialtrader/services/api/internal/flags"
	"github.com/stawilabs/socialtrader/services/api/internal/repository"
)

// TradingDeps wires multi-market trading (thin handler → business).
type TradingDeps struct {
	Markets *business.MarketService
	Trading *business.TradingService
	Addrs   chain.Addresses
	Flags   *flags.Store
}

func RegisterTradingRoutes(mux *http.ServeMux, deps TradingDeps) {
	if deps.Flags == nil {
		deps.Flags = flags.NewStore(flags.Default())
	}

	mux.HandleFunc("GET /v1/markets", func(w http.ResponseWriter, r *http.Request) {
		list, err := deps.Markets.List(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, apiError{Error: "INTERNAL", Message: err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"markets": list})
	})

	mux.HandleFunc("GET /v1/markets/{marketId}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("marketId")
		m, err := deps.Markets.Get(r.Context(), id)
		if err != nil {
			status := http.StatusNotFound
			if !errors.Is(err, repository.ErrNotFound) && !strings.Contains(err.Error(), "not found") {
				status = http.StatusBadRequest
			}
			writeJSON(w, status, apiError{Error: "NOT_FOUND", Message: err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, m)
	})

	mux.HandleFunc("GET /v1/markets/{marketId}/book", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("marketId")
		snap, err := deps.Trading.Book(r.Context(), id)
		if err != nil {
			// Never return empty success — clients must not trade on silent failures.
			msg := "chain read failed"
			if strings.Contains(err.Error(), "not configured") {
				writeJSON(w, http.StatusServiceUnavailable, apiError{Error: "READER_MISSING", Message: msg})
				return
			}
			writeJSON(w, http.StatusBadGateway, apiError{Error: "CHAIN_ERROR", Message: msg})
			return
		}
		writeJSON(w, http.StatusOK, snap)
	})

	mux.HandleFunc("GET /v1/system/solvency", func(w http.ResponseWriter, r *http.Request) {
		reps, err := deps.Trading.Solvency(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, apiError{Error: "CHAIN_ERROR", Message: "solvency check failed"})
			return
		}
		ok := true
		for _, rep := range reps {
			if !rep.OK {
				ok = false
				break
			}
		}
		status := http.StatusOK
		if !ok {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, map[string]any{"ok": ok, "tokens": reps})
	})

	mux.HandleFunc("GET /v1/portfolio/{address}", func(w http.ResponseWriter, r *http.Request) {
		addr := r.PathValue("address")
		bals, err := deps.Trading.Portfolio(r.Context(), addr)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "invalid address or chain unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"address": addr, "balances": bals})
	})

	mux.HandleFunc("POST /v1/tx/prepare", func(w http.ResponseWriter, r *http.Request) {
		f := deps.Flags.Get()
		if f.MaintenanceMode {
			writeJSON(w, http.StatusServiceUnavailable, apiError{Error: "MAINTENANCE", Message: "trading paused"})
			return
		}
		if !f.Trading {
			writeJSON(w, http.StatusNotImplemented, apiError{
				Error: "FEATURE_DISABLED", Feature: "trading", Message: "trading disabled",
			})
			return
		}
		var req chain.PrepareRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "invalid json"})
			return
		}
		tx, err := deps.Trading.Prepare(r.Context(), req.Intent, req.Params)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "prepare failed"})
			return
		}
		writeJSON(w, http.StatusOK, tx)
	})

	mux.HandleFunc("GET /v1/system/addresses", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, deps.Addrs)
	})

	// Platform integration stubs (consistent surface for profile/auth/chat later)
	mux.HandleFunc("GET /v1/platform/capabilities", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"auth":          "noop", // → antinvestor auth/OIDC/SIWE
			"profile":       "noop", // → antinvestor profile
			"notifications": "noop", // → antinvestor notification
			"payments":      "noop", // → on-ramp (non-custodial separate from vault)
			"chat":          "noop", // → stawilabs/chat
			"multi_market":  true,
			"notes":         "Swap platform.Bundle implementations without changing trading services",
		})
	})
}
