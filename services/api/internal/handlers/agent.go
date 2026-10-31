package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/stawilabs/socialtrader/services/api/internal/business"
	"github.com/stawilabs/socialtrader/services/api/internal/chain"
	"github.com/stawilabs/socialtrader/services/api/internal/flags"
)

// AgentDeps powers the AI-friendly trading surface.
type AgentDeps struct {
	Markets *business.MarketService
	Trading *business.TradingService
	Addrs   chain.Addresses
	Flags   *flags.Store
	Version string
}

// RegisterAgentRoutes exposes machine-oriented endpoints so LLMs/agents can trade with minimal ambiguity.
// Design goals: single discovery doc, explicit schemas, copy-pasteable prepare flow, no silent defaults for money.
func RegisterAgentRoutes(mux *http.ServeMux, deps AgentDeps) {
	if deps.Flags == nil {
		deps.Flags = flags.NewStore(flags.Default())
	}
	if deps.Version == "" {
		deps.Version = "lp-1.0.0"
	}

	// GET /v1/agent — one-shot discovery for AI tools
	mux.HandleFunc("GET /v1/agent", func(w http.ResponseWriter, r *http.Request) {
		list, _ := deps.Markets.List(r.Context())
		markets := make([]map[string]any, 0, len(list))
		for _, m := range list {
			markets = append(markets, map[string]any{
				"id":             m.ID,
				"symbol":         m.Symbol,
				"order_book":     m.OrderBook,
				"base":           m.Base,
				"quote":          m.Quote,
				"base_symbol":    m.BaseSymbol,
				"quote_symbol":   m.QuoteSymbol,
				"base_decimals":  m.BaseDecimals,
				"quote_decimals": m.QuoteDecimals,
				"lot_size":       m.LotSize,
				"min_notional":   m.MinNotional,
				"taker_fee_bps":  m.TakerFeeBps,
				"price_scale":    "1000000000000000000",
				"price_hint":     "price = quote_raw_units per 1e18 base (e.g. 2000000 = 2 USDC per 1 wS when quote has 6 decimals)",
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"name":        "SocialTrader Agent API",
			"version":     deps.Version,
			"description": "Non-custodial on-chain CLOB. Agents prepare calldata; users/wallets sign. Protocol earns taker fees.",
			"chain_id":    deps.Addrs.ChainID,
			"docs": map[string]string{
				"agent":      "/v1/agent",
				"openapi":    "/v1/agent/openapi.json",
				"playbook":   "/v1/agent/playbook",
				"tools":      "/v1/agent/tools",
				"human_docs": "https://github.com/stawilabs/socialtrader/blob/main/docs/AGENT_API.md",
			},
			"safety": map[string]any{
				"non_custodial":    true,
				"never_send_keys":  true,
				"signing_required": true,
				"fee_model":        "taker_bps on quote notional; default 10 bps",
				"maker_claim":      "After fill, maker must claimToFree then withdraw",
			},
			"markets": markets,
			"intents": agentIntents(),
			"quickstart": []string{
				"1. GET /v1/agent — discover markets and intents",
				"2. GET /v1/markets/{id}/book — read top of book",
				"3. Ensure user has vault free balance (mint/approve/deposit on testnets)",
				"4. POST /v1/agent/orders/prepare with JSON body (see tools schema)",
				"5. eth_sendTransaction with returned to/data/chain_id from user wallet",
				"6. Optionally GET /v1/portfolio/{address} to verify balances",
			},
			"generated_at": time.Now().UTC().Format(time.RFC3339),
		})
	})

	// Tool definitions in OpenAI-ish function schema for agent frameworks
	mux.HandleFunc("GET /v1/agent/tools", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"tools": agentTools(),
		})
	})

	// Step-by-step playbook
	mux.HandleFunc("GET /v1/agent/playbook", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"title": "Place a limit order (AI agent)",
			"steps": []map[string]any{
				{
					"step":   1,
					"action": "list_markets",
					"method": "GET",
					"path":   "/v1/markets",
				},
				{
					"step":   2,
					"action": "read_book",
					"method": "GET",
					"path":   "/v1/markets/{market_id}/book",
					"note":   "Use best_bid/best_ask to choose limit price",
				},
				{
					"step":   3,
					"action": "check_portfolio",
					"method": "GET",
					"path":   "/v1/portfolio/{wallet}",
					"note":   "Need free quote for bids, free base for asks",
				},
				{
					"step":   4,
					"action": "prepare_order",
					"method": "POST",
					"path":   "/v1/agent/orders/prepare",
					"body_example": map[string]any{
						"market":      "S_USDC",
						"side":        "buy",
						"type":        "limit",
						"price":       "2000000",
						"base_amount": "1000000000000000000",
						"wallet":      "0x…",
					},
				},
				{
					"step":   5,
					"action": "sign_and_send",
					"note":   "Wallet eth_sendTransaction({from: wallet, to, data, value: 0x0})",
				},
				{
					"step":   6,
					"action": "verify",
					"method": "GET",
					"path":   "/v1/markets/{market_id}/book",
				},
			},
			"price_encoding": map[string]string{
				"formula": "price = quote_amount_raw * 1e18 / base_amount_raw",
				"example": "2 USDC (6 dec) per 1 wS => price=2000000",
			},
			"common_errors": []map[string]string{
				{"error": "MinNotional", "fix": "Increase size or price so notional >= min_notional"},
				{"error": "NotLotMultiple", "fix": "base_amount must be multiple of lot_size"},
				{"error": "InsufficientFree", "fix": "Deposit more into AssetVault"},
				{"error": "BookFull", "fix": "Too many global open orders; cancel stale"},
			},
		})
	})

	// Simplified order prepare for agents
	mux.HandleFunc("POST /v1/agent/orders/prepare", func(w http.ResponseWriter, r *http.Request) {
		f := deps.Flags.Get()
		if f.MaintenanceMode || !f.Trading {
			writeJSON(w, http.StatusServiceUnavailable, apiError{
				Error: "TRADING_DISABLED", Message: "Trading not available",
			})
			return
		}
		var body struct {
			Market     string `json:"market"`
			Side       string `json:"side"` // buy|sell
			Type       string `json:"type"` // limit|ioc
			Price      string `json:"price"`
			BaseAmount string `json:"base_amount"`
			OrderID    string `json:"order_id"` // for cancel
			Wallet     string `json:"wallet"`
			MaxLevels  int    `json:"max_levels"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "invalid json"})
			return
		}
		market := body.Market
		if market == "" {
			market = "S_USDC"
		}
		side := strings.ToLower(body.Side)
		if side != "buy" && side != "sell" && body.Type != "cancel" {
			writeJSON(w, http.StatusBadRequest, apiError{
				Error: "VALIDATION", Message: "side must be buy or sell",
			})
			return
		}
		typ := strings.ToLower(body.Type)
		if typ == "" {
			typ = "limit"
		}

		var intent string
		params := map[string]string{"market": market}
		switch typ {
		case "limit":
			intent = "place_limit"
			params["side"] = side
			params["price"] = body.Price
			params["base_amount"] = body.BaseAmount
		case "ioc", "market":
			intent = "place_ioc"
			params["side"] = side
			params["price"] = body.Price
			params["base_amount"] = body.BaseAmount
		case "cancel":
			intent = "cancel"
			params["order_id"] = body.OrderID
		default:
			writeJSON(w, http.StatusBadRequest, apiError{
				Error: "VALIDATION", Message: "type must be limit, ioc, or cancel",
			})
			return
		}

		tx, err := deps.Trading.Prepare(r.Context(), intent, params)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "PREPARE_FAILED", Message: "prepare failed"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"intent":      intent,
			"market":      market,
			"side":        side,
			"type":        typ,
			"wallet_hint": body.Wallet,
			"transaction": tx,
			"instructions": []string{
				"Do NOT send private keys to this API.",
				"Call eth_sendTransaction from the user wallet with transaction.to and transaction.data.",
				"chain_id must match transaction.chain_id.",
				"After fill as maker, prepare claim_to_free then withdraw for proceeds.",
			},
			"next": map[string]string{
				"portfolio": "/v1/portfolio/" + nullIfEmpty(body.Wallet, "{wallet}"),
				"book":      "/v1/markets/" + market + "/book",
			},
		})
	})

	// Deposit / faucet helpers for agents on test deployments
	mux.HandleFunc("POST /v1/agent/vault/prepare", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Action string `json:"action"` // approve|deposit|withdraw|claim_to_free|mint
			Token  string `json:"token"`  // address or symbol USDC|wS
			Amount string `json:"amount"`
			Wallet string `json:"wallet"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "VALIDATION", Message: "invalid json"})
			return
		}
		action := strings.ToLower(body.Action)
		params := map[string]string{
			"amount": body.Amount,
			"token":  body.Token,
		}
		if body.Token == "USDC" || body.Token == "wS" || body.Token == "S" {
			params["symbol"] = body.Token
			delete(params, "token")
		}
		if action == "mint" {
			params["to"] = body.Wallet
		}
		tx, err := deps.Trading.Prepare(r.Context(), action, params)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, apiError{Error: "PREPARE_FAILED", Message: "prepare failed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"action":      action,
			"transaction": tx,
		})
	})

	// Minimal openapi fragment for agents
	mux.HandleFunc("GET /v1/agent/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, agentOpenAPI(deps.Addrs.ChainID))
	})
}

func nullIfEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func agentIntents() []map[string]string {
	return []map[string]string{
		{"intent": "place_limit", "via": "POST /v1/agent/orders/prepare type=limit"},
		{"intent": "place_ioc", "via": "POST /v1/agent/orders/prepare type=ioc"},
		{"intent": "cancel", "via": "POST /v1/agent/orders/prepare type=cancel"},
		{"intent": "deposit", "via": "POST /v1/agent/vault/prepare action=deposit"},
		{"intent": "approve", "via": "POST /v1/agent/vault/prepare action=approve"},
		{"intent": "claim_to_free", "via": "POST /v1/agent/vault/prepare action=claim_to_free"},
		{"intent": "withdraw", "via": "POST /v1/agent/vault/prepare action=withdraw"},
		{"intent": "mint", "via": "POST /v1/agent/vault/prepare action=mint (test/mocks only)"},
	}
}

func agentTools() []map[string]any {
	return []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "list_markets",
				"description": "List tradeable spot markets on SocialTrader",
				"parameters": map[string]any{
					"type":       "object",
					"properties": map[string]any{},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "get_order_book",
				"description": "Get top of book for a market id (e.g. S_USDC)",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"market": map[string]any{"type": "string", "description": "Market path id"},
					},
					"required": []string{"market"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "prepare_limit_order",
				"description": "Prepare unsigned limit order tx. User wallet must sign. price is quote raw per 1e18 base.",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"market":      map[string]any{"type": "string"},
						"side":        map[string]any{"type": "string", "enum": []string{"buy", "sell"}},
						"price":       map[string]any{"type": "string"},
						"base_amount": map[string]any{"type": "string"},
						"wallet":      map[string]any{"type": "string"},
					},
					"required": []string{"market", "side", "price", "base_amount"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "prepare_ioc_order",
				"description": "Prepare unsigned IOC (immediate-or-cancel) order",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"market":      map[string]any{"type": "string"},
						"side":        map[string]any{"type": "string", "enum": []string{"buy", "sell"}},
						"price":       map[string]any{"type": "string"},
						"base_amount": map[string]any{"type": "string"},
					},
					"required": []string{"market", "side", "price", "base_amount"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "get_portfolio",
				"description": "Vault balances free/reserved/claimable for a wallet",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"wallet": map[string]any{"type": "string"},
					},
					"required": []string{"wallet"},
				},
			},
		},
	}
}

func agentOpenAPI(chainID int64) map[string]any {
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "SocialTrader Agent API",
			"version":     "1.0.0",
			"description": "AI-friendly non-custodial CLOB. Prepare txs; wallets sign.",
		},
		"servers": []map[string]string{{"url": "/"}},
		"paths": map[string]any{
			"/v1/agent": map[string]any{
				"get": map[string]any{"summary": "Agent discovery document", "operationId": "agentDiscovery"},
			},
			"/v1/agent/orders/prepare": map[string]any{
				"post": map[string]any{
					"summary":     "Prepare limit/ioc/cancel order calldata",
					"operationId": "agentPrepareOrder",
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"market":      map[string]string{"type": "string"},
										"side":        map[string]any{"type": "string", "enum": []string{"buy", "sell"}},
										"type":        map[string]any{"type": "string", "enum": []string{"limit", "ioc", "cancel"}},
										"price":       map[string]string{"type": "string"},
										"base_amount": map[string]string{"type": "string"},
										"order_id":    map[string]string{"type": "string"},
										"wallet":      map[string]string{"type": "string"},
									},
									"required": []string{"side", "type"},
								},
							},
						},
					},
				},
			},
			"/v1/agent/vault/prepare": map[string]any{
				"post": map[string]any{"summary": "Prepare vault approve/deposit/withdraw/claim/mint", "operationId": "agentPrepareVault"},
			},
			"/v1/markets": map[string]any{
				"get": map[string]any{"summary": "List markets", "operationId": "listMarkets"},
			},
			"/v1/markets/{marketId}/book": map[string]any{
				"get": map[string]any{"summary": "Order book", "operationId": "getBook"},
			},
			"/v1/portfolio/{address}": map[string]any{
				"get": map[string]any{"summary": "Vault portfolio", "operationId": "getPortfolio"},
			},
		},
		"x-chain-id": chainID,
	}
}
