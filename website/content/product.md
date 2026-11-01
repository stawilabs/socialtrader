---
title: "Product"
description: "SocialTrader product overview — on-chain CLOB, vault, multi-market, social roadmap, and AI APIs."
layout: single
---

## The exchange for verified traders

SocialTrader is a **Sonic-native social trading platform** where execution and settlement are the performance proof. Unlike social apps that connect brokerage accounts or show screenshots, every order, fill, and vault balance is produced by **on-chain contracts** you can inspect.

### Core promises

| Promise | How we deliver |
|---------|----------------|
| **Real performance** | Spot CLOB fills on Sonic — not OAuth portfolio cherry-picking |
| **Non-custodial** | API prepares calldata; wallets sign; no hot-wallet user funds |
| **Social distribution** | Discover traders, leaderboards, feed (phased); copy via StrategyPool roadmap |
| **Sustainable revenue** | Transparent **taker fees** (default 0.10%) to protocol treasury |
| **One client** | Flutter app for web, mobile, and desktop |
| **AI-native** | Agent discovery, tool schemas, prepare-order APIs |

---

## What you can do today (LP-1.0)

### Trade

- **Limit orders** (GTC) — rest on book or cross the spread  
- **IOC** — take liquidity, no residual rest  
- **Cancel** open orders  
- **Deposit / withdraw / claim** via AssetVault buckets  

### Markets

- Spot pairs (starting with **S/USDC**)  
- **MarketFactory** to list new pairs without redeploying the whole stack  
- Per-market fees, lot sizes, open-order caps  

### Discover

- Live market ticker and book  
- Trading groups: pool cards with on-chain NAV return, drawdown and finality badge  
- Trust badges: on-chain settlement, non-custodial, fee transparency  

### Integrate

- Human REST API under `/v1/*`  
- **Agent API** under `/v1/agent/*` for LLMs and bots  

---

## Product architecture (simple view)

```text
Flutter app  ──►  Go API  ──►  Sonic contracts
                     │              │
                     │         AssetVault
                     │         OrderBook(s)
                     │         FeeRouter
                     │         MarketFactory
                     ▼
              Platform ports
         (auth · profile · chat · notify · payments)
```

Trading never depends on chat or payments being live. Platform services plug in when you are ready.

---

## User journeys

### Retail trader

1. Open app → connect wallet  
2. Mint (test) / acquire USDC & base asset  
3. Approve + deposit into vault  
4. Place limit or IOC on S/USDC  
5. Claim maker proceeds if you provided liquidity  
6. Withdraw free balances  

### Market maker / ops

1. Seed book with limit ladders  
2. Monitor open-order caps and TVL  
3. Withdraw protocol fees via FeeRouter  
4. List new markets with MarketFactory  

### AI agent / integrator

1. `GET /v1/agent`  
2. Read book + portfolio  
3. `POST /v1/agent/orders/prepare`  
4. User (or controlled wallet) signs tx  
5. Verify book / portfolio  

---

## Roadmap (product)

| Phase | Deliverable |
|-------|-------------|
| **LP-1.0** | Spot CLOB, vault, fees, multi-market factory, Flutter, agent API, marketing |
| **L2** | Social feed, follow graph, proof-anchored posts |
| **L3** | StrategyPool copy (O(1) per leader fill), creator profit share |
| **L4** | Referrals, points carefully, SEO depth, MM tools |
| **L5+** | More markets, advanced orders, perps only after spot is battle-tested |

---

## Why not “just another DEX”?

AMM DEXs optimize for passive liquidity. Social CEX apps optimize for distribution but weak verification. SocialTrader optimizes for **both distribution and cryptographic truth**:

- Influencers cannot fake fills that never hit the book  
- Followers can verify claims against explorer and vault state  
- Protocol revenue scales with real taker volume  

---

## Get started

- [Security model](/security/)  
- [Onboarding docs](/docs/onboarding/)  
- [Agent API](/docs/agent-api/)  
- [Architecture](/docs/architecture/)  
- [Ship readiness](/docs/ship-ready/)  
- [Launch App](/) — use the **Launch App** button in the header for the live trading client  
