---
title: "Multi-market without rewrites"
description: "How MarketFactory and the market catalog let us list pairs as data, not code forks."
date: 2026-07-05
author: "Platform Engineering"
tags: ["engineering", "markets"]
---

The fastest way to kill an exchange codebase is to hard-code the first market everywhere.

SocialTrader treats markets as **data**:

1. **On-chain** — `MarketFactory.createMarket` deploys a dedicated OrderBook and registers parameters.  
2. **Off-chain** — `addresses.json` / market repository lists symbols, decimals, books.  
3. **API** — `GET /v1/markets` + prepare with `"market": "WETH_USDC"`.  
4. **UI** — Flutter market picker binds to the catalog.  

## Isolation that scales

Each market has its own order IDs and price levels. The **AssetVault** is shared, with per-token allowlists and TVL caps. That means:

- A toxic book cannot corrupt another market’s queue structure  
- Token risk is controlled at the vault allowlist  
- Indexers can partition by `marketId`  

## Listing checklist (abridged)

- Allowlist base & quote  
- Set TVL caps  
- Create market via factory  
- Publish addresses  
- Seed liquidity  
- Confirm UI + agent discovery  

Full operator guide: [Multi-market](/docs/multi-market/).
