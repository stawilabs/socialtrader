---
title: "Multi-market"
description: "List new pairs without rewrites"
---

# Multi-market extensibility

Adding a market must **not** require rewriting the app or API core.

## On-chain

### Components

| Contract | Role |
|----------|------|
| `AssetVault` | Shared custody for **all** tokens (allowlist + TVL per token) |
| `FeeRouter` | Default + **per-market** fee overrides |
| `MarketRegistry` | Canonical metadata + pause flags |
| `OrderBook` | **One instance per market** (isolated book state) |
| `MarketFactory` | Permissioned `createMarket` — deploy book + register + fee config |

### Create a market (admin)

```solidity
factory.createMarket(
  "WETH/USDC",                 // symbol
  keccak256("WETH_USDC"),      // marketId
  weth, usdc,
  lotSize,                     // e.g. 1e15
  minNotional,                 // e.g. 1e6 (1 USDC)
  32,                          // max open orders / user
  50_000,                      // global open order cap
  5,                           // max levels / match
  10, 0                        // taker/maker bps
);
```

**Ops after create (if factory lacks vault role):**

```text
vault.setTokenAllowed(base, true)
vault.setTokenAllowed(quote, true)
vault.setMarketOperator(orderBook, true)  // factory tries this automatically
```

### Isolation properties

- Order IDs and price levels are **per OrderBook contract** (no cross-market collision).
- Caps (open orders, levels) are **per market**.
- Fees are **per marketId**.
- Solvency is **per token** in the shared vault (not per market).

## Off-chain catalog

### addresses.json

```json
{
  "markets": {
    "S_USDC": {
      "marketId": "0x…",
      "base": "wS",
      "quote": "USDC",
      "orderBook": "0x…"
    },
    "WETH_USDC": {
      "marketId": "0x…",
      "base": "WETH",
      "quote": "USDC",
      "orderBook": "0x…"
    }
  },
  "contracts": {
    "AssetVault": "0x…",
    "USDC": "0x…",
    "wS": "0x…",
    "WETH": "0x…"
  }
}
```

API loads this into `MarketRepository` at boot. No code change for a new row.

### API

| Endpoint | Multi-market |
|----------|--------------|
| `GET /v1/markets` | Lists all active |
| `GET /v1/markets/{id}` | Metadata + risk labels |
| `GET /v1/markets/{id}/book` | Reader bound to that OrderBook |
| `POST /v1/tx/prepare` | Pass `"market": "WETH_USDC"` for place/cancel |

## UI

Flutter market selector binds to `GET /v1/markets` and passes `market` into prepare intents.

## Scaling notes

| Concern | Approach |
|---------|----------|
| Many markets | Horizontal: more OrderBook contracts; vault remains shared |
| Hot market | Dedicated RPC reader instance per market id |
| Listing spam | Only MARKET_ADMIN can create; token allowlist |
| Indexer | Partition events by `marketId` topic |
| UI | Lazy-load books; don’t subscribe to all markets at once |

## Checklist: list a new market

- [ ] Token contracts audited / trusted
- [ ] `vault.setTokenAllowed` for base & quote
- [ ] TVL caps set
- [ ] `createMarket` executed; addresses recorded
- [ ] Fee bps reviewed
- [ ] addresses.json / config updated; API restarted or hot-reload
- [ ] Seed liquidity on both sides
- [ ] Flutter shows market in selector
- [ ] Run `forge test` MarketFactory suite
