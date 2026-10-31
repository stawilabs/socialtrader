---
title: "Limit orders on-chain, practically"
description: "How SocialTrader encodes price, reserves collateral, and matches limits so agents and humans execute effectively."
date: 2026-06-28
author: "Protocol Engineering"
tags: ["trading", "protocol", "agents"]
---

Placing a limit order on SocialTrader is a single contract call — but the economics matter.

## The call

```solidity
placeLimit(bool isBid, uint128 price, uint128 baseAmount)
```

- `isBid = true` → buy base with quote  
- `price` → **quote raw units per 1e18 base**  
- `baseAmount` → base wei, multiple of lot size  

Example: **2 USDC per 1 wS** with USDC 6 decimals → `price = 2_000_000`.

## What the contract does

1. Validates market, lot, min notional  
2. Attempts to **match** as taker up to `maxLevels`  
3. Rests any remainder as maker (reserves collateral)  

Marketable limits that fully fill return `orderId = 0`. Resting orders lock **reserved** vault balance until cancel or fill.

## Effective tactics

| Goal | Approach |
|------|----------|
| Fill now | Cross the book or use **IOC** |
| Provide liquidity | Rest inside the spread; claim maker proceeds later |
| Avoid leftover exposure | Prefer IOC over marketable GTC |
| Free capital | Cancel open orders; `claimToFree` then withdraw |

## For AI agents

Use `POST /v1/agent/orders/prepare` with explicit `market`, `side`, `type`, `price`, and `base_amount`. Never send private keys. Sign with the user wallet.

See the [Agent API](/docs/agent-api/) for the full playbook.
