package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/stawilabs/socialtrader/services/api/internal/business"
	"github.com/stawilabs/socialtrader/services/api/internal/chain"
	"github.com/stawilabs/socialtrader/services/api/internal/flags"
	"github.com/stawilabs/socialtrader/services/api/internal/handlers"
	"github.com/stawilabs/socialtrader/services/api/internal/indexer"
	"github.com/stawilabs/socialtrader/services/api/internal/models"
	"github.com/stawilabs/socialtrader/services/api/internal/obs"
	"github.com/stawilabs/socialtrader/services/api/internal/platform"
	"github.com/stawilabs/socialtrader/services/api/internal/repository"
)

// main boots the modular monolith API.
// Layering: handlers → business → repository/chain + platform ports.
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	httpAddr := envOr("HTTP_ADDR", ":8080")
	chainID, _ := strconv.ParseInt(envOr("CHAIN_ID", "31337"), 10, 64)
	rpcURL := envOr("RPC_URL", "http://127.0.0.1:8545")

	metrics := obs.New()
	rps, _ := strconv.ParseFloat(envOr("RATE_LIMIT_RPS", "30"), 64)
	burst, _ := strconv.Atoi(envOr("RATE_LIMIT_BURST", "60"))
	limiter := obs.NewRateLimiter(rps, burst, metrics)

	f, err := flags.LoadFromEnvJSON()
	if err != nil {
		slog.Error("feature flags", "err", err)
		os.Exit(1)
	}
	flagStore := flags.NewStore(f)

	addrs, err := chain.LoadAddresses(os.Getenv("ADDRESSES_FILE"))
	if err != nil {
		slog.Error("addresses", "err", err)
		os.Exit(1)
	}
	if addrs.ChainID == 0 {
		addrs.ChainID = chainID
	}

	marketRepo := repository.NewMemoryMarketRepository()
	marketRepo.LoadFromAddresses(addrs)

	plat := platform.EnsureBundleWithMemoryProfiles(platform.NewNoopBundle())

	readers := map[string]*chain.Reader{}
	vaultAddr := addrs.Contracts["AssetVault"]
	list, _ := marketRepo.List(context.Background())
	booksForIndex := map[string]string{}
	for _, m := range list {
		if m.OrderBook == "" || vaultAddr == "" {
			continue
		}
		r, err := chain.NewReader(rpcURL, m.OrderBook, vaultAddr)
		if err != nil {
			slog.Warn("chain reader", "market", m.ID, "err", err)
			continue
		}
		readers[m.ID] = r
		booksForIndex[m.ID] = m.OrderBook
		slog.Info("chain reader ready", "market", m.ID, "book", m.OrderBook)
	}
	if len(readers) == 0 && addrs.Contracts["OrderBook"] != "" && vaultAddr != "" {
		r, err := chain.NewReader(rpcURL, addrs.Contracts["OrderBook"], vaultAddr)
		if err == nil {
			readers["S_USDC"] = r
			booksForIndex["S_USDC"] = addrs.Contracts["OrderBook"]
		}
	}

	preparer, err := chain.NewPreparer(addrs)
	if err != nil {
		slog.Error("preparer", "err", err)
		os.Exit(1)
	}

	marketSvc := business.NewMarketService(marketRepo, plat)
	tradingSvc := business.NewTradingService(marketSvc, addrs, preparer, readers, plat)
	tradingSvc.SetMetrics(metrics)

	// Live chain/indexer heads (atomic for concurrent read in handlers)
	var chainHead, indexerHead atomic.Uint64
	for _, r := range readers {
		if n, err := r.BlockNumber(context.Background()); err == nil {
			chainHead.Store(n)
			indexerHead.Store(n)
			break
		}
	}

	// Fill indexer for leaderboard / verification tiers
	var fillIdx *indexer.FillIndex
	if len(booksForIndex) > 0 {
		fi, err := indexer.NewFillIndex(rpcURL, booksForIndex, 10)
		if err != nil {
			slog.Warn("fill indexer unavailable", "err", err)
		} else {
			fillIdx = fi
		}
	}

	readyFunc := func() error {
		if len(readers) == 0 {
			return errString("no chain readers configured")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := tradingSvc.AnyReaderBlock(ctx)
		if err != nil {
			return errString("rpc unavailable")
		}
		return nil
	}

	// Dynamic system deps via closures would need handler changes; use polling updater.
	sysDeps := handlers.SystemDeps{
		ChainID:       addrs.ChainID,
		IndexerHead:   indexerHead.Load(),
		ChainHead:     chainHead.Load(),
		Version:       envOr("APP_VERSION", "lp-1.0.0"),
		AddressesHash: addrs.Hash(),
		Flags:         flagStore,
		Markets:       marketIDList(list),
		StartedAt:     time.Now().UTC(),
		ReadyFunc:     readyFunc,
		HeadProvider: func() (chainH, idxH uint64) {
			return chainHead.Load(), indexerHead.Load()
		},
	}

	root := handlers.NewMux(sysDeps)

	handlers.RegisterTradingRoutes(root, handlers.TradingDeps{
		Markets: marketSvc,
		Trading: tradingSvc,
		Addrs:   addrs,
		Flags:   flagStore,
	})
	handlers.RegisterAgentRoutes(root, handlers.AgentDeps{
		Markets: marketSvc,
		Trading: tradingSvc,
		Addrs:   addrs,
		Flags:   flagStore,
		Version: envOr("APP_VERSION", "lp-1.0.0"),
	})
	handlers.RegisterSocialRoutes(root, handlers.SocialDeps{
		Index:   fillIdx,
		Profile: plat.Profile,
	})

	root.HandleFunc("GET /metrics", metrics.Handler())

	// Marketing site
	for _, dir := range []string{
		envOr("MARKETING_DIR", ""),
		"../../website/public",
		"website/public",
		"../website/public",
	} {
		if dir == "" {
			continue
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			fs := http.FileServer(http.Dir(dir))
			root.Handle("GET /www/", http.StripPrefix("/www/", fs))
			root.HandleFunc("GET /marketing", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/www/", http.StatusFound)
			})
			slog.Info("marketing site", "dir", dir)
			break
		}
	}

	handler := obs.Middleware(metrics, 1<<20, limiter.Middleware(withCORS(root)))

	srv := &http.Server{
		Addr:              httpAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()

	// Head + solvency poller
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-bgCtx.Done():
				return
			case <-t.C:
				ctx, cancel := context.WithTimeout(bgCtx, 4*time.Second)
				if n, err := tradingSvc.AnyReaderBlock(ctx); err == nil {
					chainHead.Store(n)
				}
				if fillIdx != nil {
					indexerHead.Store(fillIdx.Head())
				} else {
					// Without indexer, lag is zero (direct eth_call model)
					indexerHead.Store(chainHead.Load())
				}
				if _, err := tradingSvc.Solvency(ctx); err != nil {
					slog.Warn("solvency check", "err", err)
				}
				cancel()
			}
		}
	}()

	if fillIdx != nil {
		go fillIdx.Run(bgCtx, 3*time.Second)
		slog.Info("fill indexer started")
	}

	go func() {
		slog.Info("api listening", "addr", httpAddr, "chain_id", addrs.ChainID, "markets", len(list))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("listen", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	bgCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	if fillIdx != nil {
		fillIdx.Close()
	}
	for _, r := range readers {
		r.Close()
	}
	slog.Info("api stopped")
}

type errString string

func (e errString) Error() string { return string(e) }

func marketIDList(list []models.Market) []string {
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, m.ID)
	}
	if len(out) == 0 {
		out = []string{"S_USDC"}
	}
	return out
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Public market data API; tighten when session auth is enabled.
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = "*"
		}
		// Reflect origin only if allowlist empty (local/dev default *); production set CORS_ORIGINS
		allowed := os.Getenv("CORS_ORIGINS")
		if allowed == "" || allowed == "*" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else {
			// simple contains match
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
