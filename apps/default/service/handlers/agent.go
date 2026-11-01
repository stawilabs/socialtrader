package handlers

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/pitabwire/util"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
	"github.com/stawilabs/socialtrader/pkg/chain"
)

// AgentDeps powers the machine-oriented JSON surface: discovery for AI
// tools and the capabilities the chat app gates its UI on.
type AgentDeps struct {
	Markets       business.MarketCatalog
	Addrs         chain.Addresses
	Version       string
	CanCreatePool bool
}

const (
	procedurePrepareTx    = "/socialtrader.v1.TradingService/PrepareTx"
	procedureListMarkets  = "/socialtrader.v1.MarketService/ListMarkets"
	procedureGetBook      = "/socialtrader.v1.MarketService/GetBook"
	procedureGetPortfolio = "/socialtrader.v1.TradingService/GetPortfolio"
	procedureListPools    = "/socialtrader.v1.PoolService/ListPools"
	procedurePoolDeposit  = "/socialtrader.v1.PoolService/PreparePoolDeposit"
	procedurePoolApproval = "/socialtrader.v1.PoolService/PreparePoolApproval"
	procedureLeaderOrder  = "/socialtrader.v1.PoolService/PrepareLeaderOrder"
)

// RegisterAgentRoutes mounts the JSON discovery documents on mux. Every
// prepare entry points at the Connect procedures' JSON form, generated from
// the same protos the Connect API serves.
func RegisterAgentRoutes(mux *http.ServeMux, deps AgentDeps) {
	if deps.Version == "" {
		deps.Version = "dev"
	}
	mux.HandleFunc("GET /v1/agent", func(w http.ResponseWriter, r *http.Request) {
		markets, ids := deps.marketDocs(r)
		writeJSON(r, w, map[string]any{
			"name":        "SocialTrader Agent API",
			"version":     deps.Version,
			"description": "Non-custodial on-chain CLOB and group strategy pools. Agents prepare calldata; wallets sign.",
			"chain_id":    deps.Addrs.ChainID,
			"docs": map[string]string{
				"agent":        "/v1/agent",
				"openapi":      "/openapi.yaml",
				"playbook":     "/v1/agent/playbook",
				"tools":        "/v1/agent/tools",
				"capabilities": "/v1/system/capabilities",
			},
			"safety": map[string]any{
				"non_custodial":    true,
				"never_send_keys":  true,
				"signing_required": true,
				"fee_model":        "taker_bps on quote notional; pool performance fee above the high-water mark",
				"maker_claim":      "After a fill, a maker must claimToFree then withdraw",
			},
			"capabilities": deps.capabilities(),
			"markets":      markets,
			"market_ids":   ids,
			"procedures": map[string]string{
				"list_markets":          procedureListMarkets,
				"get_book":              procedureGetBook,
				"prepare_tx":            procedurePrepareTx,
				"get_portfolio":         procedureGetPortfolio,
				"list_pools":            procedureListPools,
				"prepare_pool_approval": procedurePoolApproval,
				"prepare_pool_deposit":  procedurePoolDeposit,
				"prepare_leader_order":  procedureLeaderOrder,
			},
			"quickstart": []string{
				"1. GET /v1/agent to discover markets and procedures",
				"2. POST " + procedureGetBook + " {\"market_id\":\"S_USDC\"} to read the top of book",
				"3. Ensure the wallet has vault free balance (approve + deposit via " + procedurePrepareTx + ")",
				"4. POST " + procedurePrepareTx + " {\"intent\":\"place_limit\",\"params\":{...}} to prepare an order",
				"5. eth_sendTransaction with the returned to/data/chain_id from the user wallet",
				"6. POST " + procedureGetPortfolio + " to verify balances",
				"Joining a group: POST " + procedurePoolApproval + " {\"pool\",\"assets\"} and send it, then POST " +
					procedurePoolDeposit + " {\"pool\",\"assets\",\"receiver\",\"owner\"} (FAILED_PRECONDITION until the approval is mined) and send that",
			},
			"generated_at": time.Now().UTC().Format(time.RFC3339),
		})
	})

	mux.HandleFunc("GET /v1/agent/tools", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(r, w, map[string]any{"tools": agentTools()})
	})

	mux.HandleFunc("GET /v1/agent/playbook", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(r, w, agentPlaybook())
	})

	mux.HandleFunc("GET /v1/system/capabilities", func(w http.ResponseWriter, r *http.Request) {
		_, ids := deps.marketDocs(r)
		writeJSON(r, w, map[string]any{
			"api_version":  "v1",
			"chain_id":     deps.Addrs.ChainID,
			"markets":      ids,
			"capabilities": deps.capabilities(),
		})
	})
}

func (d AgentDeps) capabilities() map[string]any {
	return map[string]any{
		"socialtrader_create_pool": d.CanCreatePool,
		"multi_market":             true,
		"pools":                    true,
		"wallet_link":              true,
	}
}

func (d AgentDeps) marketDocs(r *http.Request) ([]map[string]any, []string) {
	list, err := d.Markets.List(r.Context())
	if err != nil {
		util.Log(r.Context()).WithError(err).Warn("agent -- could not list markets")
	}
	docs := make([]map[string]any, 0, len(list))
	ids := make([]string, 0, len(list))
	for _, m := range list {
		ids = append(ids, m.GetID())
		docs = append(docs, map[string]any{
			"id":             m.GetID(),
			"symbol":         m.Symbol,
			"market_id":      m.MarketID,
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
			"price_hint":     "price = quote raw units per 1e18 base (2000000 = 2 USDC per 1 wS with a 6-decimal quote)",
		})
	}
	sort.Strings(ids)
	return docs, ids
}

func agentTools() []map[string]any {
	tool := func(name, desc, procedure string, props map[string]any, required ...string) map[string]any {
		return map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        name,
				"description": desc,
				"procedure":   procedure,
				"parameters":  map[string]any{"type": "object", "properties": props, "required": required},
			},
		}
	}
	str := map[string]any{"type": "string"}
	return []map[string]any{
		tool("list_markets", "List tradeable spot markets", procedureListMarkets, map[string]any{}),
		tool("get_order_book", "Top of book for a market id (e.g. S_USDC)", procedureGetBook,
			map[string]any{"market_id": str}, "market_id"),
		tool("prepare_limit_order", "Prepare an unsigned limit order: intent place_limit with params market, side, price, base_amount",
			procedurePrepareTx, map[string]any{"intent": str, "params": map[string]any{"type": "object"}}, "intent", "params"),
		tool("prepare_ioc_order", "Prepare an unsigned IOC order: intent place_ioc", procedurePrepareTx,
			map[string]any{"intent": str, "params": map[string]any{"type": "object"}}, "intent", "params"),
		tool("get_portfolio", "Vault balances free/reserved/claimable for a wallet", procedureGetPortfolio,
			map[string]any{"wallet": str}, "wallet"),
		tool("list_pools", "Strategy pools with NAV and verification tier", procedureListPools, map[string]any{}),
		tool("prepare_pool_approval", "Prepare the quote-token approval a pool deposit needs (send before the first deposit)",
			procedurePoolApproval, map[string]any{"pool": str, "assets": str}, "pool", "assets"),
		tool("prepare_pool_deposit", "Prepare an unsigned pool deposit; with owner set it fails until the owner's allowance covers assets",
			procedurePoolDeposit, map[string]any{"pool": str, "assets": str, "receiver": str, "owner": str}, "pool", "assets", "receiver"),
	}
}

func agentPlaybook() map[string]any {
	return map[string]any{
		"title": "Place a limit order (AI agent)",
		"steps": []map[string]any{
			{"step": 1, "action": "list_markets", "method": "POST", "path": procedureListMarkets},
			{"step": 2, "action": "read_book", "method": "POST", "path": procedureGetBook,
				"note": "Use best_bid/best_ask to choose a limit price"},
			{"step": 3, "action": "check_portfolio", "method": "POST", "path": procedureGetPortfolio,
				"note": "Need free quote for bids, free base for asks"},
			{"step": 4, "action": "prepare_order", "method": "POST", "path": procedurePrepareTx,
				"body_example": map[string]any{"intent": "place_limit", "params": map[string]string{
					"market": "S_USDC", "side": "buy", "price": "2000000", "base_amount": "1000000000000000000"}}},
			{"step": 5, "action": "sign_and_send", "note": "Wallet eth_sendTransaction({from: wallet, to, data, value: 0x0})"},
			{"step": 6, "action": "verify", "method": "POST", "path": procedureGetBook},
		},
		"price_encoding": map[string]string{
			"formula": "price = quote_amount_raw * 1e18 / base_amount_raw",
			"example": "2 USDC (6 dec) per 1 wS => price=2000000",
		},
		"common_errors": []map[string]string{
			{"error": "MinNotional", "fix": "Increase size or price so notional >= min_notional"},
			{"error": "NotLotMultiple", "fix": "base_amount must be a multiple of lot_size"},
			{"error": "InsufficientFree", "fix": "Deposit more into the AssetVault"},
			{"error": "BookFull", "fix": "Too many open orders; cancel stale ones"},
		},
	}
}

func writeJSON(r *http.Request, w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		util.Log(r.Context()).WithError(err).Warn("agent -- could not write response")
	}
}
