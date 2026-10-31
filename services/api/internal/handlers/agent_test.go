package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stawilabs/socialtrader/services/api/internal/business"
	"github.com/stawilabs/socialtrader/services/api/internal/chain"
	"github.com/stawilabs/socialtrader/services/api/internal/flags"
	"github.com/stawilabs/socialtrader/services/api/internal/handlers"
	"github.com/stawilabs/socialtrader/services/api/internal/models"
	"github.com/stawilabs/socialtrader/services/api/internal/platform"
	"github.com/stawilabs/socialtrader/services/api/internal/repository"
	"github.com/stretchr/testify/require"
)

func agentMux(t *testing.T) http.Handler {
	t.Helper()
	addrs := chain.Addresses{
		ChainID: 31337,
		Contracts: map[string]string{
			"AssetVault": "0x1111111111111111111111111111111111111111",
			"OrderBook":  "0x2222222222222222222222222222222222222222",
			"USDC":       "0x3333333333333333333333333333333333333333",
			"wS":         "0x4444444444444444444444444444444444444444",
		},
		Markets: map[string]chain.Market{
			"S_USDC": {OrderBook: "0x2222222222222222222222222222222222222222"},
		},
	}
	repo := repository.NewMemoryMarketRepository()
	repo.LoadFromAddresses(addrs)
	_ = repo.Upsert(context.Background(), models.Market{
		ID: "S_USDC", Symbol: "S/USDC", Active: true,
		OrderBook: "0x2222222222222222222222222222222222222222",
		Base:      "0x4444444444444444444444444444444444444444",
		Quote:     "0x3333333333333333333333333333333333333333",
	})
	plat := platform.NewNoopBundle()
	markets := business.NewMarketService(repo, plat)
	prep, err := chain.NewPreparer(addrs)
	require.NoError(t, err)
	trading := business.NewTradingService(markets, addrs, prep, nil, plat)
	mux := http.NewServeMux()
	handlers.RegisterAgentRoutes(mux, handlers.AgentDeps{
		Markets: markets,
		Trading: trading,
		Addrs:   addrs,
		Flags:   flags.NewStore(flags.Default()),
	})
	return mux
}

func TestAgentDiscovery(t *testing.T) {
	mux := agentMux(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/agent", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Contains(t, body, "quickstart")
	require.Contains(t, body, "markets")
	require.Contains(t, body, "intents")
}

func TestAgentPrepareLimit(t *testing.T) {
	mux := agentMux(t)
	body := `{"market":"S_USDC","side":"buy","type":"limit","price":"2000000","base_amount":"1000000000000000000"}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/agent/orders/prepare", bytes.NewBufferString(body)))
	require.Equal(t, http.StatusOK, rec.Code)
	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.Equal(t, true, out["ok"])
	require.Contains(t, out, "transaction")
}

func TestAgentTools(t *testing.T) {
	mux := agentMux(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/agent/tools", nil))
	require.Equal(t, http.StatusOK, rec.Code)
}
