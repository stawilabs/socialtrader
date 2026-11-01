package tests_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/frametests"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	iconfig "github.com/stawilabs/socialtrader/apps/default/config"
	"github.com/stawilabs/socialtrader/apps/default/service/app"
	"github.com/stawilabs/socialtrader/apps/default/service/chat"
	"github.com/stawilabs/socialtrader/apps/default/service/health"
	"github.com/stawilabs/socialtrader/apps/default/tests"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// quietChain is a chain.Backend with one empty block and no logs.
type quietChain struct{}

// deadChain is a chain.Backend whose node never answers.
type deadChain struct{ quietChain }

func (deadChain) BlockNumber(context.Context) (uint64, error) { return 0, errors.New("rpc down") }

func (quietChain) FilterLogs(context.Context, ethereum.FilterQuery) ([]types.Log, error) {
	return nil, nil
}
func (quietChain) BlockNumber(context.Context) (uint64, error) { return 1, nil }
func (quietChain) HeaderByNumber(_ context.Context, n *big.Int) (*types.Header, error) {
	if n == nil {
		n = big.NewInt(1)
	}
	return &types.Header{Number: n}, nil
}
func (quietChain) CallContract(context.Context, ethereum.CallMsg, *big.Int) ([]byte, error) {
	return nil, ethereum.NotFound
}

type BootTestSuite struct {
	tests.BaseTestSuite
}

func TestBootTestSuite(t *testing.T) {
	suite.Run(t, new(BootTestSuite))
}

func localAddrs() chain.Addresses {
	return chain.Addresses{ChainID: 31337, Network: "anvil", Contracts: map[string]string{
		"AssetVault": "0x1111111111111111111111111111111111111111", "OrderBook": "0x2222222222222222222222222222222222222222",
		"USDC": "0x3333333333333333333333333333333333333333", "wS": "0x4444444444444444444444444444444444444444",
		"PoolFactory": "0x5555555555555555555555555555555555555555",
	}, Markets: map[string]chain.Market{
		"S_USDC": {MarketID: "0x" + strings.Repeat("ab", 32), Base: "wS", Quote: "USDC",
			OrderBook: "0x2222222222222222222222222222222222222222"},
	}}
}

func (s *BootTestSuite) TestBoot_ServesHealthSpecAgentAndConnect() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		driver, getServer := frametests.WithHTTPTestDriver()
		ctx, _ := s.CreateServiceWith(t, dep, driver, func(ctx context.Context, svc *frame.Service) []frame.Option {
			cfg, err := config.FromEnv[iconfig.SocialTraderConfig]()
			require.NoError(t, err)
			cfg.ChainID = 31337
			opts, err := app.Options(ctx, svc, &cfg, app.Deps{
				Backend: quietChain{}, Addrs: localAddrs(), Chat: chat.NewFake(),
			})
			require.NoError(t, err)
			return opts
		})
		srv := getServer()
		require.NotNil(t, srv)
		base := srv.URL
		get := func(path string) (int, []byte) {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
			require.NoError(t, err)
			res, err := srv.Client().Do(req)
			require.NoError(t, err)
			defer util.CloseAndLogOnError(ctx, res.Body, "close response body")
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			return res.StatusCode, body
		}

		status, _ := get("/healthz")
		require.Equal(t, http.StatusOK, status)

		status, body := get("/openapi.yaml")
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, string(body), "socialtrader.v1.PoolService/ListPools")

		status, body = get("/v1/agent")
		require.Equal(t, http.StatusOK, status)
		var agent map[string]any
		require.NoError(t, json.Unmarshal(body, &agent))
		markets, _ := agent["markets"].([]any)
		require.Len(t, markets, 1, "the agent doc lists the deployment's markets")
		caps, _ := agent["capabilities"].(map[string]any)
		require.Equal(t, false, caps["socialtrader_create_pool"], "no creator key in this boot")
		require.Contains(t, string(body), "quickstart")

		status, body = get("/v1/system/capabilities")
		require.Equal(t, http.StatusOK, status)
		var sysCaps struct {
			APIVersion   string         `json:"api_version"`
			ChainID      int64          `json:"chain_id"`
			Markets      []string       `json:"markets"`
			Capabilities map[string]any `json:"capabilities"`
		}
		require.NoError(t, json.Unmarshal(body, &sysCaps))
		require.Equal(t, "v1", sysCaps.APIVersion)
		require.Equal(t, int64(31337), sysCaps.ChainID)
		require.Equal(t, []string{"S_USDC"}, sysCaps.Markets)
		require.Equal(t, false, sysCaps.Capabilities["socialtrader_create_pool"])

		status, _ = get("/v1/agent/tools")
		require.Equal(t, http.StatusOK, status)
		status, _ = get("/v1/agent/playbook")
		require.Equal(t, http.StatusOK, status)

		// Public Connect procedure, Connect JSON, no token.
		post := func(path, payload string, headers map[string]string) (int, []byte) {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, strings.NewReader(payload))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			res, err := srv.Client().Do(req)
			require.NoError(t, err)
			defer util.CloseAndLogOnError(ctx, res.Body, "close response body")
			b, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			return res.StatusCode, b
		}
		status, body = post("/socialtrader.v1.MarketService/ListMarkets", `{}`, nil)
		require.Equal(t, http.StatusOK, status, string(body))
		require.Contains(t, string(body), "S_USDC")

		status, body = post("/socialtrader.v1.TradingService/PrepareTx",
			`{"intent":"approve","params":{"symbol":"USDC","amount":"5"}}`, nil)
		require.Equal(t, http.StatusOK, status, string(body))
		require.Contains(t, string(body), "0x3333333333333333333333333333333333333333")

		// Authenticated-only procedure without a token is refused.
		status, body = post("/socialtrader.v1.LinkService/GetLinkedWallet", `{}`, nil)
		require.Equal(t, http.StatusUnauthorized, status, string(body))

		// A public procedure with a bad token is refused too: a presented
		// credential is always checked.
		status, _ = post("/socialtrader.v1.MarketService/ListMarkets", `{}`,
			map[string]string{"Authorization": "Bearer not-a-token"})
		require.Equal(t, http.StatusUnauthorized, status)

		_ = common.Address{}
	})
}

func (s *BootTestSuite) TestBoot_ReadyzFailsWhenTheChainIsDown() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		driver, getServer := frametests.WithHTTPTestDriver()
		ctx, _ := s.CreateServiceWith(t, dep, driver, func(ctx context.Context, svc *frame.Service) []frame.Option {
			cfg, err := config.FromEnv[iconfig.SocialTraderConfig]()
			require.NoError(t, err)
			cfg.ChainID = 31337
			backend := deadChain{}
			svc.AddHealthCheck(health.ChainChecker{Head: backend, Timeout: 200 * time.Millisecond})
			opts, err := app.Options(ctx, svc, &cfg, app.Deps{Backend: backend, Addrs: localAddrs(), Chat: chat.NewFake()})
			require.NoError(t, err)
			return opts
		})
		srv := getServer()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/readyz", nil)
		require.NoError(t, err)
		res, err := srv.Client().Do(req)
		require.NoError(t, err)
		defer util.CloseAndLogOnError(ctx, res.Body, "close response body")
		require.Equal(t, http.StatusServiceUnavailable, res.StatusCode, "a pod whose node is unreachable is not ready")
	})
}
