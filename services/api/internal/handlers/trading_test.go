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

func testTradingMux(t *testing.T) http.Handler {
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
			"S_USDC": {OrderBook: "0x2222222222222222222222222222222222222222", MarketID: "0xabc"},
		},
	}
	repo := repository.NewMemoryMarketRepository()
	repo.LoadFromAddresses(addrs)
	// ensure base/quote addresses
	_ = repo.Upsert(context.Background(), models.Market{
		ID: "S_USDC", Symbol: "S/USDC", MarketID: "0xabc",
		Base:       "0x4444444444444444444444444444444444444444",
		Quote:      "0x3333333333333333333333333333333333333333",
		OrderBook:  "0x2222222222222222222222222222222222222222",
		BaseSymbol: "wS", QuoteSymbol: "USDC", Active: true, VerifiedListing: true,
	})
	plat := platform.NewNoopBundle()
	markets := business.NewMarketService(repo, plat)
	prep, err := chain.NewPreparer(addrs)
	require.NoError(t, err)
	trading := business.NewTradingService(markets, addrs, prep, nil, plat)

	mux := http.NewServeMux()
	handlers.RegisterTradingRoutes(mux, handlers.TradingDeps{
		Markets: markets,
		Trading: trading,
		Addrs:   addrs,
		Flags:   flags.NewStore(flags.Default()),
	})
	return mux
}

func TestPreparePlaceLimit_EncodesCalldata(t *testing.T) {
	mux := testTradingMux(t)
	body := `{"intent":"place_limit","params":{"side":"buy","price":"2000000","base_amount":"1000000000000000000","market":"S_USDC"}}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/tx/prepare", bytes.NewBufferString(body)))
	require.Equal(t, http.StatusOK, rec.Code)
	var tx chain.PreparedTx
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tx))
	require.Equal(t, "0x2222222222222222222222222222222222222222", tx.To)
	require.True(t, len(tx.Data) > 10)
}

func TestPrepareUnknownIntent(t *testing.T) {
	mux := testTradingMux(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/tx/prepare",
		bytes.NewBufferString(`{"intent":"nope","params":{}}`)))
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestMarketsList(t *testing.T) {
	mux := testTradingMux(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/markets", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.NotEmpty(t, body["markets"])
}

func TestPlatformCapabilities(t *testing.T) {
	mux := testTradingMux(t)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/platform/capabilities", nil))
	require.Equal(t, http.StatusOK, rec.Code)
}
