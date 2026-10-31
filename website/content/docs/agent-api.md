---
title: "Agent API"
description: "AI-friendly order placement"
---

# Agent API — AI-friendly trading

SocialTrader is designed so **language models and automated agents** can place orders with minimal ambiguity.

## Golden rules for agents

1. **Never send private keys** to the API.
2. Always call **`GET /v1/agent`** first (discovery).
3. **Prepare → sign → send**: API returns unsigned calldata; the wallet signs.
4. Encode **price** as quote raw units per **1e18** base.
5. Pass **`market`** explicitly (e.g. `S_USDC`) for multi-market.

## Discovery

```http
GET /v1/agent
```

Returns markets, intents, safety notes, and quickstart steps.

```http
GET /v1/agent/tools
```

OpenAI-style tool definitions for function calling.

```http
GET /v1/agent/playbook
```

Ordered steps + common errors.

```http
GET /v1/agent/openapi.json
```

Machine-readable OpenAPI fragment.

## Place a limit order

```bash
curl -s -X POST "$API/v1/agent/orders/prepare" \
  -H 'content-type: application/json' \
  -d '{
    "market": "S_USDC",
    "side": "buy",
    "type": "limit",
    "price": "2000000",
    "base_amount": "1000000000000000000",
    "wallet": "0xYourWallet"
  }'
```

Response:

```json
{
  "ok": true,
  "transaction": {
    "to": "0xOrderBook…",
    "data": "0x…",
    "value": "0",
    "chain_id": 31337,
    "description": "Place limit buy"
  },
  "instructions": ["…"]
}
```

Then:

```js
await ethereum.request({
  method: "eth_sendTransaction",
  params: [{ from: wallet, to: tx.to, data: tx.data, value: "0x0" }]
});
```

## IOC (take liquidity, no rest)

```json
{ "market": "S_USDC", "side": "sell", "type": "ioc", "price": "1900000", "base_amount": "1e18" }
```

## Vault ops for agents

```bash
POST /v1/agent/vault/prepare
{
  "action": "deposit",   // approve | deposit | withdraw | claim_to_free | mint
  "token": "USDC",       // or 0x address
  "amount": "1000000000",
  "wallet": "0x…"        // required for mint
}
```

## Price encoding cheat sheet

| Human price | Quote decimals | On-chain `price` |
|-------------|----------------|------------------|
| 2.00 USDC per 1 wS | 6 | `2000000` |
| 1.50 USDC per 1 wS | 6 | `1500000` |
| 2500 USDC per 1 WETH | 6 | `2500000000` |

`notional = base_amount * price / 1e18`

## Recommended agent loop

```
list_markets → get_order_book → get_portfolio
  → (mint/approve/deposit if testnet)
  → prepare_limit_order or prepare_ioc_order
  → user_sign_tx
  → get_portfolio / get_order_book
  → if maker fill: claim_to_free → withdraw
```

## Human API (same backend)

Agents may also use `/v1/tx/prepare` with raw intents — see [API.md](./API.md).

## Safety

| Risk | Mitigation |
|------|------------|
| Agent over-trading | UI + user must still sign |
| Wrong market | Explicit `market` id required |
| Wrong price scale | Documented in `/v1/agent` and market `price_hint` |
| Draining vault | Only user wallet can withdraw free balances |
