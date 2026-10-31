---
title: "System design"
description: "Full protocol and product design"
---

# SocialTrader: Sonic-Native Social Trading Exchange

| Field | Value |
|-------|-------|
| **Document** | System Design — Full On-Chain Spot CLOB + Social Copy Trading |
| **Author** | TBD (Stawi Labs Engineering) |
| **Date** | 2026-07-10 |
| **Status** | Draft (Rev 5 — deploy-now + day-one extensibility) |
| **Audience** | Senior engineers implementing and operating the greenfield monorepo |
| **Repo** | `/home/j/code/stawilabs/socialtrader` (empty; structure proposed herein) |
| **Normative language** | **MUST** / **SHOULD** / **MAY** — sections marked **NORMATIVE** bind implementers; sketches marked **ILLUSTRATIVE** may evolve in PRs without design change |
| **Scale thesis** | Cost and chain state **MUST** scale with *active market structure* (open orders, deposits, leader trades)—**not** with registered user count. Billions of users are viable only via participation tiers + O(1) pooled copy. |
| **Deploy thesis** | Ship a **complete Launch Package (LP-1.0)** that is operable in production immediately (testnet → mainnet beta), with **extension endpoints, flags, and hooks stubbed from day one** so L2–L5 attach without rewrites. |

---

## Table of Contents

1. [Overview](#1-overview)
2. [Background & Motivation](#2-background--motivation)
3. [Goals & Non-Goals](#3-goals--non-goals)
4. [Product Vision, Positioning & Virality](#4-product-vision-positioning--virality)
5. [Domain Model & Trust Architecture](#5-domain-model--trust-architecture)
6. [Monorepo Structure](#6-monorepo-structure)
7. [Proposed Design — System Architecture](#7-proposed-design--system-architecture)
8. [Full On-Chain Spot CLOB](#8-full-on-chain-spot-clob)
9. [Vault & Custody Model](#9-vault--custody-model)
10. [FeeRouter Economics & FeeM Strategy](#10-feerouter-economics--feem-strategy)
11. [Copy Trading](#11-copy-trading)
12. [Reputation & Leaderboard](#12-reputation--leaderboard)
13. [Social Layer](#13-social-layer)
14. [Backend Services Architecture](#14-backend-services-architecture)
15. [Client Apps](#15-client-apps)
16. [Smart Contract Interfaces](#16-smart-contract-interfaces)
17. [API / Interface Changes](#17-api--interface-changes)
18. [Data Model Changes](#18-data-model-changes)
19. [Security Threat Model](#19-security-threat-model)
20. [Observability, SLOs & Ops](#20-observability-slos--ops)
21. [Alternatives Considered](#21-alternatives-considered)
22. [Rollout Plan & Success Metrics](#22-rollout-plan--success-metrics)
23. [Risks & Mitigations](#23-risks--mitigations)
24. [Key Decisions](#24-key-decisions)
25. [Open Questions](#25-open-questions)
26. [References](#26-references)
27. [PR Plan](#27-pr-plan)
28. [Appendix A — Numerical Scenarios](#28-appendix-a--numerical-scenarios)
29. [Appendix B — Gas & State Budget](#29-appendix-b--gas--state-budget)
30. [Appendix C — Concurrency & Fund-Safety Matrix](#30-appendix-c--concurrency--fund-safety-matrix)
31. [Scale Architecture & Cost Bounds (Global / Billion Users)](#31-scale-architecture--cost-bounds-global--billion-users)
32. [Appendix D — Cost Model Worked Examples](#32-appendix-d--cost-model-worked-examples)
33. [Launch Package LP-1.0 — Deploy Immediately](#33-launch-package-lp-10--deploy-immediately)
34. [Day-One Extensibility Endpoints](#34-day-one-extensibility-endpoints)
35. [Complete API Surface (OpenAPI Contract)](#35-complete-api-surface-openapi-contract)
36. [Operations, Deploy Pipeline & Runbooks](#36-operations-deploy-pipeline--runbooks)
37. [Implementation Sprint Plan (Fast Path)](#37-implementation-sprint-plan-fast-path)
38. [Appendix E — Config, Feature Flags & Addresses Manifest](#38-appendix-e--config-feature-flags--addresses-manifest)
39. [Appendix F — Go-Live Checklists](#39-appendix-f--go-live-checklists)

---

## 1. Overview

SocialTrader is a **Sonic-native social trading exchange** whose core promise is: *every influencer’s trading performance is real, on-chain, and copyable*. Unlike social trading apps that verify traders via connected brokerage portfolios and social proof (e.g. Invo), SocialTrader makes **execution and settlement themselves** the source of truth. Orders, fills, portfolio balances, copy allocations, and realized PnL live in a **fully on-chain central limit order book (CLOB)** on Sonic.

The product combines three pillars:

1. **On-chain spot CLOB** (Clober/LOBSTER-inspired data structures; clean-room implementation, not a blind fork) for S/USDC and later ecosystem pairs.
2. **Social layer** (follow graph, feed, profiles) that *anchors claims* to on-chain facts with **verification tiers** (never “Verified” on non-finalized data).
3. **Controlled copy-trading vaults** (post-MVP thin launch: beta-flagged) with hard risk limits, **marketable IOC child orders only in V1**, keeper-assisted execution, and creator fees only on follower *realized profit*.

Sonic is the intentional home: sub-second finality, EVM compatibility, and **Fee Monetization (FeeM)**—builders can earn up to ~90% of network gas fees their contracts generate (treat as **opportunistic** revenue; re-verify policy/addresses at implement time)—turn high transactional intensity into a unit-economics amplifier.

**Thin launch MVP:** deposit → S/USDC limit/market → claim → public profile with finalized verified PnL → risk-adjusted leaderboard. **Copy trading, social posts, referrals, Next.js SEO, creator FIFO fees** ship as staged phases after CLOB+vault are proven (see §3, §22).

**V1 ships spot only.** Perps deferred.

**Global scale (Rev 4):** A naive “every user places orders; every follower gets a child order” design **cannot** support hundreds of millions to billions of users without becoming prohibititively expensive (gas, state growth, keeper load). This design **rejects that model**. Instead:

1. **Most users never touch the order book** (spectators + social + pooled copy shares).
2. **Book cost is bounded** by hard open-order caps, sparse vault maps, lazy claim, and gas budgets—not user registration count.
3. **Default copy is O(1) per leader fill** via **StrategyPool** (share-NAV / ERC-4626-like), not O(followers).
4. **Custom per-follower risk allocation** remains available but is **hard-capped** (premium path), never the viral default.

See **§31** for normative scale architecture and **§32** for cost math.

**Deploy-now (Rev 5):** Implementation targets **Launch Package LP-1.0** — a full vertical product you can operate on Sonic testnet within the fast-path sprints, then promote to mainnet beta under TVL caps:

| Included in LP-1.0 (live) | Stubbed from day one (not live logic) |
|---------------------------|----------------------------------------|
| Contracts: vault, CLOB S/USDC, fees, profiles, pause/TVL | StrategyPool, Mode B, referrals, points modules (interfaces + factory hooks + disabled flags) |
| Backend: api + indexer + leaderboard | keeper/notifier binaries present, no-op or flag-off |
| Client: Flutter trade + portfolio + leaderboard + deposit | Social/copy screens routed but gated |
| Ops: compose + k8s manifests + Grafana + runbooks | Multi-region, full MM portal |

**Extension rule (KD56):** Every future surface (social, copy, referrals, multi-market, hybrid match, paymaster) has a **named extension point** in contracts and/or OpenAPI **in LP-1.0**, even if handlers return `501` / contracts revert `FEATURE_DISABLED`. No “we’ll redesign the API later.”

---

## 2. Background & Motivation

### 2.1 Market problem

Social trading has a credibility crisis:

| Model | How performance is “verified” | Failure mode |
|-------|-------------------------------|--------------|
| Screenshot / discretionary posts | Self-reported | Fabrication |
| Brokerage OAuth (eToro-style, Invo-style) | Connected accounts | Selective linking, multi-account cherry-picking, off-platform hedging |
| Off-chain matching DEXs with social UI | Operator-controlled books | Censorship, opaque fills, composability loss |
| AMM + portfolio trackers | On-chain but not intentional trading UX | No limit orders, no MM-friendly book, weak “trader” identity |

### 2.2 Why full on-chain CLOB + social works *now*

1. **Network performance**: Sonic targets high TPS with **sub-second finality** and full EVM compatibility (Chain ID `146`, RPC `https://rpc.soniclabs.com`). *Assumption to re-validate before locking gas SLOs.*
2. **LOBSTER-class data structures**: Manual maker claim, segmented segment trees, octopus heaps reduce taker cost vs naive O(n) settlement. Gas class relative to Uniswap is a **literature-backed aspiration**; our targets are stretch goals until the gas spike PR proves them on Sonic (§29).

### 2.3 Why Sonic FeeM changes the unit economics

- User pays gas in **S**; validators take a fixed share; remainder may accrue to FeeM for registered apps (docs historically cite ~90% builder share—**re-verify at implementation**).
- FeeM attributes gas including sub-calls; proxy registration attributes implementation gas to proxy.
- High place/cancel/claim volume can become revenue, but **FeeM MUST NOT fund the plan-of-record for keeper gas** (copy spam can force gas spend). Treat FeeM as opportunistic; trading fees fund ops.

### 2.4 Pain points this design addresses

- Fake alpha → re-derivable from fills.
- Uncapped copy → hard on-chain risk + total exposure caps.
- Opaque fees → explicit FeeRouter; profit-only creator fee when copy ships.
- Centralized matching → on-chain match/settle; keepers only trigger authorized copy.
- Social without substance → proof objects + verification tiers.

---

## 3. Goals & Non-Goals

### 3.1 Launch tiers (NORMATIVE)

| Tier | Codename | Scope | Success signal |
|------|----------|-------|----------------|
| **L0** | Scaffold | Monorepo, CI, Foundry+Go, docker-compose, OpenAPI, FeatureGate, hook stubs | CI green; `make up` |
| **L1 / LP-1.0** | **Deploy unit** | Full Launch Package §33: vault+CLOB+fees+profiles+indexer+API+leaderboard+Flutter trade+ops/runbooks+admin flags; extension stubs for L2–L4 | Testnet public operable; mainnet-beta under TVL cap |
| **L2 Social** | Social layer | Follow graph; basic posts+proofs; notifications; share cards (Flutter only) | Follow + verified post works |
| **L3 Copy beta** | Risk-capped mirror | **StrategyPool Mode A (default, O(1))**; optional Mode B custom ≤256; leader skin; pool HWM fee; fillCommit if Mode B; fidelity UI | Pool trade gas independent of depositors; Mode B capped |
| **L4 Growth** | Incentives | Referrals on-chain; FeeM ops maturity; MM dashboard/maker rebates; points (Phase 4 only); Next.js SEO shell | Liquidity + distribution |
| **L5+** | Expand | Multi-market strategies; advanced order types; perps (separate design) | — |

### 3.2 Goals mapped to tiers

| ID | Goal | Tier |
|----|------|------|
| G1 | Fully on-chain spot CLOB S/USDC | L1 |
| G2 | Escrow vault deposit/withdraw + TVL caps | L1 |
| G3 | Public profiles + verified PnL (finalized) | L1 |
| G4 | Risk-adjusted leaderboard | L1 |
| G5 | Flutter trade/portfolio/leaderboard | L1 |
| G6 | Go modular monolith indexer+API | L1 |
| G7 | Protocol trading fees in FeeRouter | L1 |
| G8 | Follow + posts + proof badges | L2 |
| G9 | Copy via StrategyPool O(1); optional capped Mode B | L3 |
| G10 | Creator fee on realized profit only (pool HWM / Mode B FIFO) | L3 |
| G11 | Referral fee share | L4 |
| G12 | FeeM registration | L1 (register early); optimize L4 |
| G13 | Next.js SEO | L4 (optional, non-blocking) |

### 3.3 Non-Goals (explicitly out of L1–L3)

- Perps, margin, leverage, options
- Multi-market strategies (L1–L3: **one market per strategy**; only S/USDC market exists)
- 100 markets; user-created unlisted tokens
- Fully decentralized social
- Governance token / DAO
- Fiat/mobile-money on-ramps
- Uncapped or blind copy
- Competing on CEX latency
- Points/quests before L4
- Resting limit child orders for copy (Mode B V1 = **IOC/market only**)
- Unbounded per-follower on-chain copy or O(F) gas paths
- Treating registered user count as a CLOB capacity requirement

### 3.4 Cut list (ordered by risk if schedule slips)

1. Next.js SEO (PR optional)
2. Notifications polish
3. Referral program
4. Social posts (keep profiles+follow only)
5. Creator FIFO complexity → delay copy public enable
6. Multi-level market orders beyond 5 levels
7. Geometric tick sophistication → coarser ticks if gas fails

---

## 4. Product Vision, Positioning & Virality

### 4.1 Positioning statement

> **For** crypto-native traders and followers who distrust screenshot alpha  
> **SocialTrader is** a Sonic-native social exchange  
> **that** makes every trade, portfolio, and copy result verifiable on a full on-chain CLOB  
> **unlike** Invo / eToro-style apps and hybrid DEXs  
> **because** performance is settlement, not a connected portfolio story.

**Compete on:** trust, transparency, social distribution, verified performance, Sonic-native incentives.  
**Do not compete on:** raw matching latency vs Binance/Hyperliquid.

### 4.2 Core user journeys

```mermaid
flowchart LR
  subgraph L1
    A[Connect wallet] --> B[Deposit]
    B --> C[Trade S/USDC]
    C --> D[Claim maker proceeds]
    D --> E[Profile + leaderboard]
  end
  subgraph L2
    E --> F[Follow + feed]
  end
  subgraph L3
    E --> G[Allocate to strategy]
    G --> H[Keeper IOC copy]
    H --> I[Realize + creator fee]
  end
```

### 4.3 Virality loops

| Loop | Tier | On-chain anchor | Control |
|------|------|-----------------|---------|
| Leaderboard share | L1 | Finalized metrics | Min sample; no green badge if lag/degraded |
| Verified trade cards | L2 | Fill ids + `as_of_block` | Proof id watermark on share images |
| Referral fee share | L4 | ReferralRegistry once | Bind on first deposit only |
| Copy proof cards | L3 | Allocation realized PnL | Finalized tier only |
| Creator recruit | L3 | Profit-only fee | Fee frozen at allocate-time |
| Points/quests | L4 only | Optional merkle later | Sybil gates; not L1 |

### 4.4 Risk labels & anti-scam-factory (NORMATIVE product controls)

- Always show: max drawdown, sample size, markets (spot only), follower aggregate PnL (when copy live), **copy lag / MEV risk** label.
- **Top** leaderboard: ≥50 fills AND ≥14 unique days AND `verification_tier ≥ finalized`.
- **New** board: no default “Start copying” primary CTA until **copy eligibility** thresholds met (separate from New): ≥30d history, ≥100 fills, MDD disclosed, strategy cooling period elapsed.
- **Strategy cooling period:** 72h after `createStrategy` / reopen before accepting capital (L3).
- No uncapped marketing APY; UI forbids estimated APY strings without proof.
- Share cards: watermark `proof_id` + verification tier; screenshot of non-finalized UI must not claim Verified.
- T&S: report/hide with **24h** admin SLA for P1 scam reports (runbook).
- Points: **Phase L4 only** (KD below).

---

## 5. Domain Model & Trust Architecture

### 5.1 On-chain truth vs off-chain social

| Domain | Authority | Storage |
|--------|-----------|---------|
| Orders, cancels, fills, claims | Contracts | Sonic |
| Deposits, withdrawals, reserves | `AssetVault` | Sonic |
| Fill records for copy attestation | `OrderBook` / `FillRegistry` view | Sonic |
| Copy allocations, inventory lots, HWM | `CopyTradingVault` | Sonic |
| Fees | `FeeRouter` | Sonic |
| Follow, posts, likes, notifications | Backend | PostgreSQL |
| Leaderboard display cache | Backend | Valkey; recomputable |
| Verification tier computation | Backend (+ optional client RPC) | Derived |

**Rule:** Money, ranking-for-money, and copy eligibility MUST be on-chain state or a pure function of indexed on-chain events with `formula_version` + `as_of_block` + **verification tier**.

### 5.2 Verification tiers (NORMATIVE) — Issue 8

| Tier | Code | Definition | UI chrome |
|------|------|------------|-----------|
| Unverified | `unverified` | No proof or proof failed | No badge |
| Indexed | `indexed` | Indexer ingested; block not yet past reorg depth | Grey “Indexing…” |
| Finalized | `finalized` | `block_number ≤ head - REORG_DEPTH` (MVP `REORG_DEPTH=10`) | Green **Verified** allowed |
| RPC matched | `rpc_matched` | Client/SDK re-checked critical fields via RPC against contract | Green + “RPC checked” optional |

**MUST NOT** show green “Verified Performance” on `indexed` or during indexer degraded mode (`lag > SLO` or `vault_balance_divergence` alert).

Client SDK **SHOULD** support optional independent proof check (`packages/dart_sdk` proof module).

### 5.3 Core domain entities

```mermaid
erDiagram
  UserWallet ||--o| TraderProfile : binds
  TraderProfile ||--o{ Order : places
  TraderProfile ||--o{ Post : authors
  Market ||--o{ Order : contains
  Order ||--o{ Fill : generates
  Fill ||--o{ FeeAccrual : splits
  Strategy ||--o{ Allocation : attracts
  Allocation ||--o{ InventoryLot : holds
  Allocation ||--o{ CopyExecution : spawns
  Fill ||--o| CopyExecution : attests
```

### 5.4 Trust boundaries

```mermaid
flowchart TB
  subgraph Trustless
    CLOB[OrderBook + FillRegistry]
    V[AssetVault]
    CV[CopyTradingVault]
    FR[FeeRouter]
  end
  subgraph Ops
    K[Copy Keeper]
    IDX[Indexer]
    API[API]
  end
  W[Wallet] --> Trustless
  K -->|executeCopy only| CV
  CV -->|place IOC as vault| CLOB
  IDX -->|read| Trustless
  API --> IDX
```

Keeper compromise MUST NOT move funds except along paths authorized by follower risk params and attested fills.

---

## 6. Monorepo Structure (NORMATIVE for LP-1.0)

```text
socialtrader/
├── apps/
│   ├── mobile/                      # Flutter (primary client; LP-1.0)
│   │   ├── lib/
│   │   │   ├── features/{trade,portfolio,leaderboard,auth,profile,social,copy}/
│   │   │   ├── core/{api,chain,flags,theme,router}/
│   │   │   └── main.dart
│   │   └── pubspec.yaml
│   ├── web/                         # Optional L4 SEO; stub package.json OK in LP-1.0
│   └── admin/                       # Minimal ops web (flags, pause, TVL) — LP-1.0 thin
├── services/
│   └── api/                         # Go modular monolith (single module)
│       ├── cmd/
│       │   ├── api/                 # HTTP + Connect; ALWAYS on
│       │   ├── indexer/             # ALWAYS on for LP-1.0
│       │   ├── leaderboard/         # ALWAYS on for LP-1.0
│       │   ├── keeper/              # binary ships; --disabled until L3
│       │   ├── notifier/            # binary ships; --disabled until L2
│       │   └── migrate/
│       ├── internal/
│       │   ├── handlers/            # versioned /v1/*
│       │   ├── business/
│       │   ├── repository/
│       │   ├── chain/               # ethclient, abis, address book
│       │   ├── events/              # NATS publish/subscribe
│       │   ├── cache/               # Valkey
│       │   ├── flags/               # feature flags (DB + env)
│       │   ├── ext/                 # extension registry (hooks)
│       │   └── obs/                 # OTel metrics/logs/traces
│       ├── migrations/              # numbered SQL; chain tables first
│       ├── openapi/openapi.yaml     # source of truth for public API
│       └── configs/{local,testnet,mainnet}.yaml
├── contracts/
│   ├── src/
│   │   ├── clob/                    # OrderBook, MarketFactory, libs
│   │   ├── vault/                   # AssetVault
│   │   ├── fees/                    # FeeRouter, ReferralRegistry (stub ok)
│   │   ├── profile/                 # TraderProfileRegistry
│   │   ├── copy/                    # StrategyVault, StrategyPool, CTV (deployed disabled)
│   │   ├── hooks/                   # IMatchHook, IDepositHook, IFeeHook
│   │   ├── upgrade/                 # Proxy, timelock, roles
│   │   └── interfaces/
│   ├── test/ invariants/
│   ├── script/{DeployLP1.s.sol,ConfigureMarket.s.sol,RegisterFeeM.s.sol}
│   ├── deployments/{sonic-testnet,sonic-mainnet}/addresses.json
│   └── foundry.toml
├── packages/
│   ├── abis/                        # generated JSON ABIs + addresses
│   ├── openapi/                     # published copy of API contract
│   ├── dart_sdk/                    # generated from OpenAPI
│   └── proto/                       # optional internal RPC later
├── deploy/
│   ├── compose/docker-compose.yml   # full local stack
│   ├── k8s/{base,overlays/testnet,overlays/mainnet}/
│   ├── grafana/{dashboards,alerts}.yaml
│   └── terraform/                   # optional infra; not blocking LP-1.0
├── docs/
│   ├── DESIGN.md                    # this file
│   ├── runbooks/
│   ├── adrs/
│   └── api/                         # human API notes
├── Makefile
├── .github/workflows/{ci,contracts,deploy-testnet}.yml
└── README.md                        # 15-minute local up instructions
```

**LP-1.0 rule:** Empty directories for L2–L4 features still contain `README.md` + package stub so CI and imports resolve. No “create module later and rewire monorepo.”

---

## 7. Proposed Design — System Architecture

### 7.1 Logical architecture

Same modular monolith + Sonic contracts as Rev 1. Multiple `cmd/*` binaries; single Go module.

### 7.2 Request / event flows

**Trade (user):** wallet → OrderBook/AssetVault → indexer → API/Valkey.

**Copy (L3):** `OrderMatched` + `FillCommitment` (StrategyVault trader) → indexer JetStream → keeper → `executeCopy(FillCalldata)` verifies `fillCommit` → CTV IOC via AssetVault → aggregate `CopyExecuted` / inventory lots. Creator fees only on follower `realize` → FeeRouter.

### 7.3 Quantitative targets

| Metric | L1 target | L3 / scale target | Notes |
|--------|-----------|-------------------|-------|
| Registered users (app) | — | **Unbounded** (billions OK) | Off-chain identity + SIWE; **zero** chain cost until deposit |
| Concurrent **book participants** | — | **≪ open-order cap** | Not equal to user count |
| Markets | 1 | 1 → few | S/USDC first |
| Indexer lag p99 | < 5s beta / < 2s | < 2s | Reliability SLO |
| API read p95 book | < 150ms / < 100ms | < 50ms | Cache-first; book is hot path |
| Open orders / market | 10k soft / **50k hard** | same | **Hard cost ceiling** on book state |
| Open orders / user / market | **≤ 32** (Rev 4, was 100) | same | MM can use multiple EOAs if needed |
| Max price levels / tx | **5** | 5–10 if gas OK | Bound match gas |
| Gas place / match1 / claim | Stretch 150k / 200k / 80k | prove PR-08c | User-paid; FeeM offsets protocol |
| StrategyPool followers | — | **Unbounded** | O(1) gas per leader trade |
| Custom risk allocations / strategy | — | **hard ≤ 256** (default 64) | O(batch) premium path only |
| Keeper reaction p50 (pool) | — | < 3s | One net trade, not N |
| Max copy fill age | — | 60s skip | Pool + custom |
| Chain storage per idle spectator | **0** | **0** | Sparse maps only |

**Cost invariant (NORMATIVE — KD46):** Marginal cost of user \(N+1\) registering or following socially is **$0 on-chain**. Marginal cost of user \(N+1\) depositing into a StrategyPool is **O(1) SSTORE** on first deposit only. Marginal cost of a leader fill with \(F\) pool depositors is **O(1)** in \(F\).

---

## 8. Full On-Chain Spot CLOB

### 8.1 Design principles (clean-room LOBSTER-inspired)

1. Manual maker claim (taker updates total claimable; makers `claim`).
2. Segment tree for queue sums; segmented packing for gas.
3. Heap of active ticks (octopus-style compression).
4. Price as tick index (geometric MVP ratio **1.001**).
5. Quote-unit quantization (uint64 units).
6. **Self-trade prevention at match layer (NORMATIVE):** if taker address == maker address, skip that maker order (continue to next); if same `profileId` linked set is known only off-chain—on-chain STP is **same msg.sender / same trader id** stored on order. Profile-graph wash is leaderboard-layer.

### 8.2 Components

| Contract | Path | Role |
|----------|------|------|
| MarketFactory | `contracts/src/clob/MarketFactory.sol` | Create markets |
| MarketRegistry | `.../MarketRegistry.sol` | Tick, lot, min, fees, pause, TVL hooks |
| OrderBook | `.../OrderBook.sol` | Book + match + claim |
| Fill commitments | inside OrderBook (§8.11, L3-enabled) | Short-retention fill attestation for copy |
| SegmentTree / PriceHeap / PriceBook | `.../lib/` | Structures |
| AssetVault | `contracts/src/vault/` | Custody: free / reserved / **claimable** |
| StrategyVault | `contracts/src/copy/StrategyVault.sol` | L3 only: leader isolated trading account |
| CopyTradingVault | `contracts/src/copy/CopyTradingVault.sol` | L3 only: follower allocations |

### 8.3 Market parameters (S/USDC L1)

| Param | Value |
|-------|-------|
| Base | wS (wrapped S) |
| Quote | Canonical USDC on Sonic — **confirm address at deploy; block listing if wrong** |
| Price book | Geometric 1.001 |
| Lot size | 0.01 S |
| Min notional | 1 USDC |
| Max open orders / user / market | **32** (Rev 4 — tighter spam/MM discipline) |
| Max open orders / market (global) | **50,000** hard (**primary anti-expense control** on book state) |
| Max price levels crossed / tx | **5** L1 (raise only after PR-08c) |
| Tree capacity / level | 32,768 open (reuse claimed/canceled indices **only** when zero claimable) |
| Order TTL (optional flag) | Default **off** L1; L4 MAY enable max rest age (e.g. 7d) with permissionless `expire` |
| TVL cap per market quote side | Progressive (e.g. $50k → $500k → unlimited) via admin |
| Dust / min notional | **1 USDC** — prevents cheap book pollution |

### 8.4 Order lifecycle

```mermaid
stateDiagram-v2
  [*] --> Open: placeLimit
  Open --> Partial: match
  Partial --> Filled: fully matched
  Open --> Filled: fully matched
  Open --> Canceled: cancel
  Partial --> Canceled: cancel remainder
  Filled --> Claimable: auto (maker proceeds)
  Partial --> Claimable: filled portion
  Canceled --> Claimable: if any fill before cancel
  Claimable --> Claimed: claim
  Claimed --> [*]
```

**Cancel-after-partial (NORMATIVE):** cancel releases *remaining* reserved units only; filled portion stays claimable via claim range; tree leaf reduced for unfilled; claim ranges of later orders adjust via segment tree (see Appendix A Scenario 1).

### 8.5 Matching rules

- Price-time priority within tick.
- Crossing limit matches immediately then rests remainder (GTC).
- Market/IOC: take up to `maxLevels` and `maxInOrMinOut`; remainder canceled/refunded (no rest for market).
- STP: same trader address cannot match own resting order.
- Events **MUST** include maker + taker identities and fee fields (§16).

### 8.6 Claim range math

As LOBSTER: claimable \(c(T,[\alpha,\beta])=\min(\max(0,T-\alpha),\beta-\alpha)\). Segment tree supplies prefix sums so cancels do not rewrite all subsequent stored ranges.

### 8.7 MEV (candid)

Full on-chain CLOB is MEV-visible. V1: slippage bounds, max levels, UI education, prefer limits for humans. Copy-specific MEV in §11.9. Private orderflow = research.

### 8.8 Spam prevention (strengthened)

- Min notional + lot + per-user open cap + **global market open-order hard cap**
- Optional **cancel fee** (1 bps of residual notional or fixed quote dust) — config flag default off L1, on if griefed
- Optional resting bond (Phase L4)
- Tree index reuse only when order fully claimed or canceled with zero claimable
- **Mandatory invariant tests:** `invariant_treeReuse_noDoubleSpend`, `invariant_globalOpenOrderCap`

### 8.9 Gas strategy

- Pack ticks/units; gas snapshots in CI; fail >10% regression without approval
- Targets are **stretch** until PR gas-spike proves them (§29)
- L1 maxLevels=5 bounds multi-level gas

### 8.10 Native S

**KD:** wS only on book; `depositNative` wraps; withdraw may unwrap. Auto-wrap UX documented.

### 8.11 Fill attestation storage & retention (NORMATIVE) — Rev 3

Copy requires on-chain attestation of leader fills without unbounded state growth.

**L1 default (no copy):** OrderBook **MUST NOT** store full multi-slot `Fill` structs on every match. Emit rich `OrderMatched` events only; match gas stays in stretch budget without permanent fill `SSTORE`s.

**L3 enablement (copy feature flag / market flag `fillCommitmentsEnabled`):** On each match, OrderBook writes a **compact commitment**:

```text
fillCommit[fillId] = keccak256(abi.encode(
  fillId, marketId, trader, /* maker or taker role party being attested: the non-IOC counterparty leader is always the strategy vault as trader when they take or their address when they make — see below */
  isBuyFromLeaderPerspective,
  tick, unitAmount, timestamp, blockNumber
))
fillMeta[fillId] = packed { timestamp:u64, blockNumber:u64, trader:address } // optional packing; min fields for age + identity checks without full re-supply
```

**Attestation pattern (chosen NORMATIVE):** hybrid **commitment + calldata re-supply**:

1. At match: store `fillCommit[fillId]` (1 slot) + packed age/trader header (1 slot). **No** full struct dump.
2. `executeCopy(allocationId, sourceFillId, FillCalldata calldata f, …)` requires `keccak256(encode(f)) == fillCommit[sourceFillId]` and `f.trader == strategy.strategyVault` and age checks.
3. After successful copy **or** when `block.timestamp > fill.timestamp + FILL_RETENTION` (NORMATIVE: `FILL_RETENTION = MAX_COPY_AGE + 1 hours` reorg/ops margin, default **MAX_COPY_AGE=60s → retention ≈ 1h+** use **2 hours** wall clock for simplicity), anyone MAY call `pruneFill(fillId)` which zeros commitment if age exceeded (or only if no pending copies—simpler: prune only when `timestamp + FILL_RETENTION < now`).

**Retention:** commitments live ≥ `FILL_RETENTION`; after that pruneable. Copy of pruned fills reverts `FILL_EXPIRED` / missing commit (same class as `KEEPER_TIMEOUT`).

**Gas:** budget **+5–10k** per match when commitments enabled (1–2 `SSTORE` cold worst-case amortized with packing). Full multi-field `getFill` returning a fat struct is **not** L1-required; L3 uses `getFillHeader(fillId)` + commitment verify.

**Leader identity on fill:** `trader` in commitment is the **StrategyVault** address for both maker and taker fills placed by that vault (`msg.sender` at place time).

---

## 9. Vault & Custody Model

### 9.1 Three-bucket balances (NORMATIVE) — Rev 3

Path: `contracts/src/vault/AssetVault.sol`

Every user (EOA, StrategyVault, CopyTradingVault) has per-token:

| Bucket | Meaning | Withdraw? | Used by |
|--------|---------|-----------|---------|
| **free** | Unencumbered internal balance | Yes (`withdraw`) | Deposits; post-claim proceeds; released reserves |
| **reserved** | Locked for open orders | No | `placeLimit` / pre-IOC lock |
| **claimable** | Maker proceeds from lazy claim (LOBSTER) not yet claimed | No until `claimToFree` | Match credits maker here; `OrderBook.claim` moves to free |

**Also held at vault level (not per-user trading buckets):**

| Bucket | Meaning |
|--------|---------|
| **protocolFees** | Accrued trading fees awaiting FeeRouter pull / already attributed |
| **feeRouterCredits** | Optional: fees pushed to FeeRouter same tx; if FeeRouter holds ERC20 separately, vault protocolFees may be zero |

**Global solvency (NORMATIVE):**

```text
token.balanceOf(AssetVault) >=
    Σ_user free[user][token]
  + Σ_user reserved[user][token]
  + Σ_user claimable[user][token]
  + protocolFees[token]
  (+ any explicit FeeRouter balance still custodied in vault)
```

`invariant_vaultSolvency` **MUST** include **claimable**.

### 9.2 AssetVault API (NORMATIVE)

User:

- `deposit(token, amount)` → `free += amount`
- `withdraw(token, amount)` → requires `amount ≤ free`; never reserved/claimable
- `depositNative` / `withdrawNative` as before

Market (`onlyRole(MARKET)` = OrderBook):

- `reserve(user, token, amount)` : free → reserved
- `release(user, token, amount)` : reserved → free (cancel remainder)
- `settleFill(...)` — see §9.3
- `creditClaimable(user, token, amount)` : may be internal to settleFill
- `claimToFree(user, token, amount)` : claimable → free (**only OrderBook** after verifying claim range math, or OrderBook pulls via `claimToFree` after its own accounting)

Admin:

- `setTvlCap`, `pause(depositsPaused, withdrawPaused, claimPaused)` 

**Pause policy (refined):**

| Scope | Default on “matching pause” | Solvency crisis |
|-------|----------------------------|-----------------|
| New deposits | Paused | Paused |
| New orders / reserve | Paused | Paused |
| Copy execute | Paused | Paused |
| **free withdraw** | **Remains enabled** | Paused |
| **claim → free** | Remains enabled (user can move claimable→free then withdraw free) | Paused if crisis |
| Reserved | Stuck until unpause + cancel path | Manual runbook |

### 9.3 settleFill semantics with lazy maker claim (NORMATIVE)

Spot match example: **taker buys base** (takerIsBuy=true): taker pays quote (+ taker fee); maker delivers base; maker is owed quote (lazy).

**Vault effects (single settleFill call per matched maker slice):**

1. **Taker quote:** `reserved[taker][quote] -= quoteGross` (or free if IOC reserved in-tx); split `quoteNetToMaker` + `takerFee` + `makerFee` per fee schedule.
2. **Taker base:** `free[taker][base] += baseAmount` (base received immediately—taker settlement is eager).
3. **Maker base:** `reserved[maker][base] -= baseAmount` (their resting sell reserved base).
4. **Maker quote proceeds:** `claimable[maker][quote] += quoteNetToMaker` — **NOT** free. This is the lazy-claim credit.
5. **Fees:** `protocolFees[quote] += takerFee + makerFee` (then FeeRouter `onFill` may re-attribute accounting; tokens may stay in vault until claim).

**Taker sells base** (symmetric): taker free/reserved base down; taker free quote up (eager); maker bid reserved quote down; maker **claimable[base]** up.

**OrderBook.claim(orderId):**

1. Compute claimable units via claim-range vs T.
2. Determine `baseOut` / `quoteOut` owed for that order.
3. Call `AssetVault.claimToFree(maker, token, amount)` for each token owed (reduces claimable, increases free).
4. Emit `OrderClaimed`.

**Does not contradict LOBSTER:** taker path never loops makers to transfer; only updates total claimable T + vault claimable buckets for the matched size in O(1) per price level slice already being processed.

### 9.4 Deposit / withdraw / close-out

- Withdraw **free only**.
- To exit fully: `cancelAll` → `claim` all claimable orders → `withdraw(free)`.
- App multi-call helper; not one atomic protocol bankrupter.

### 9.5 Foundry invariants (mandatory names)

- `invariant_vaultSolvency` — three user buckets + protocolFees
- `invariant_claimable_nonNegative`
- `invariant_reserveLteConsistent`
- `invariant_claimToFree_conservation` — claim moves claimable→free only
- `invariant_noNegativeBalances`
- Continuous off-chain: `vault_balance_divergence` launch requirement (L1)

### 9.6 Roles

| Role | Can |
|------|-----|
| User / StrategyVault / CTV as user | deposit/withdraw free; place/cancel as trader |
| OrderBook | reserve, release, settleFill (incl. credit claimable), claimToFree |
| CopyTradingVault | places IOC as itself; allocate/withdraw followers via vault credits |
| FeeRouter | claim protocol fee tokens from vault fee bucket |
| Guardian / Admin | pause scopes, TVL, fee caps within hard limits; **cannot** seize free/claimable |

---

## 10. FeeRouter Economics & FeeM Strategy

### 10.1 Fee types

| Fee | When | Tier |
|-----|------|------|
| Protocol taker/maker | On fill | L1 |
| Referral share of protocol fee | On referred user fill | L4 |
| Creator profit fee | On allocation realize | L3 |
| FeeM | Continuous gas | L1 register; L4 optimize |

### 10.2 Schedule (hard caps on-chain)

| Param | Default | Cap |
|-------|---------|-----|
| Taker | 5 bps | 30 bps |
| Maker | 0 bps | 10 bps |
| Creator (of profit) | 1000 bps | 2000 bps; **frozen per allocation** |
| Referral | 10% of protocol fee | 50% of protocol fee |

**Rounding (NORMATIVE):** all fee amounts `floor` toward protocol/treasury; wei dust stays in vault fee bucket; never round against user principal on withdraw.

### 10.3 FeeRouter (unified NORMATIVE interface — §16.6)

Hooks: `onFill`, `accrueCreatorProfitFee`, `claimProtocol`, `claimCreator`, `claimReferral`. Maker rebate path: `onFill` supports signed maker fee (negative = rebate from protocol buffer)—**wire accounting in L1 even if rebate bps=0** to avoid redesign.

### 10.4 Worked example — trading fees

Fill notional 10,000 USDC, taker 5 bps, maker 0:

- Taker fee = floor(10000e6 * 5 / 10000) = 5e6 (5 USDC)
- Maker fee = 0
- If referrer set: referral = floor(5e6 * 10 / 100) = 0.5e6; protocol = 4.5e6

### 10.5 Worked example — creator profit fee (L3)

See Appendix A Scenario 2. Rule: `profit = max(0, proceeds - costBasis - tradingFeesAttributed)`; `creatorFee = floor(profit * feeBps / 10000)`; fee bps snapshotted at `allocate`. **Immediately** accrue to FeeRouter (never follower-withdrawable).

### 10.6 Referral bind (NORMATIVE)

- Referrer set **once**, on **first successful deposit** (not first trade).
- Self-referral and cyclic pairs rejected.
- Wash-referral: rewards only from protocol fee on fills; no bonus for deposit alone.

### 10.7 FeeM strategy

- Register factory, implementation proxies, vault, fee router, profile, copy vault when deployed.
- Prefer few proxies.
- **Re-verify** registrar addresses and proxy attribution against current Sonic docs at implement time (addresses in §16.8 are historical snapshots, not eternal truth).
- FeeM is **opportunistic**; keeper gas funded from protocol treasury budget with **per-strategy gas spend rate limit** (L3).

### 10.8 Strategy fee mutability (NORMATIVE)

- `creatorFeeBps` on Strategy is a **ceiling default**.
- Each Allocation stores immutable `creatorFeeBps` at allocate time.
- Strategy owner MAY lower default for new allocators; raising default does not affect existing allocations.
- Market allowlist for L3 is single market id immutable on strategy; new markets require new strategy (Phase L5 multi-market).

---

## 11. Copy Trading (L3 — NORMATIVE when enabled)

### 11.0 Product label (honest) + scale modes (Rev 4)

Copy is a **risk-capped mirror**, not guaranteed proportional execution. UI must say so.

**Rev 4 critical change for scale:** There are **two** copy modes. Viral default **MUST** be pool mode.

| Mode | Product name | Cost vs followers \(F\) | Risk controls | When to use |
|------|--------------|------------------------|---------------|-------------|
| **A — StrategyPool** | “Copy (shared)” | **O(1)** per leader fill | Pool-level risk + optional user soft caps off-chain only | **Default / viral path; billions of depositors OK** |
| **B — Custom allocation** | “Copy (custom limits)” | **O(batch size)** per fill (SSTORE per alloc) | Full on-chain per-user caps | **Premium, hard-capped count** |

**NORMATIVE (KD47):** Public marketing, share cards, and default “Start copying” CTA open **Mode A**. Mode B is advanced settings with explicit “higher gas / limited slots” disclosure. Soft cap of 500 followers/strategy from Rev 2 is **obsolete for Mode A**.

Mode B retains Rev 3 per-allocation machinery (§11.2–11.11) with **hard max allocations per strategy** (default **64**, absolute max **256**).

### 11.1 StrategyVault (first-class L3 contract) — single equity path

**KD23 (locked, single path):** There is **no** StrategyNavOracle and **no** optional MarkPoster for safety-critical checks.

| Contract | Path | Role |
|----------|------|------|
| `StrategyVault` | `contracts/src/copy/StrategyVault.sol` | Isolated leader account per strategy; sole trader identity for attested fills |
| `StrategyPool` | `contracts/src/copy/StrategyPool.sol` | **Mode A:** ERC-4626-like share pool; capital trades **with** leader via same StrategyVault or dedicated pool vault under leader control — see §11.0A |
| `CopyTradingVault` | `contracts/src/copy/CopyTradingVault.sol` | **Mode B only:** per-follower allocations; EXECUTOR `executeCopy` |

**Lifecycle:**

1. Leader `CopyTradingVault.createStrategy(marketId, feeDefault, maxTotalCopied)` deploys or registers a **StrategyVault** clone: `strategyId → strategyVault` immutable binding.
2. Leader deposits quote/base into StrategyVault via `StrategyVault.deposit` → credits **AssetVault.free[strategyVault][token]** (StrategyVault holds no raw ERC20 long-term; it is a controller that always uses AssetVault—same three buckets).
3. Leader places orders with `msg.sender == strategyVault` (StrategyVault forwards `placeLimit`/`placeIoc` to OrderBook).
4. Fills commit `trader = strategyVault` (§8.11).
5. \(E_t\) **NORMATIVE view:**

```text
equityQuote(strategyVault) =
    free[sv][quote] + reserved[sv][quote] + claimable[sv][quote]
  + markBound(baseInventory)   // base free+reserved+claimable converted at mark
  - 0  // no pending creator fees on leader vault
```

**Mark for risk/equity (NORMATIVE, no poster):** `OrderBook.lastTradePrice(marketId)` (last matched tick→price), winsorized for display off-chain; **on-chain risk checks** use:

```text
mark = lastTradePrice
// conservative bounds for drawdown / open notional:
markDown = mark * (1e4 - MARK_BOUND_BPS) / 1e4   // e.g. 50 bps
markUp   = mark * (1e4 + MARK_BOUND_BPS) / 1e4
// long inventory valued at markDown for equity/HWM; open sell exposure at markUp if needed
```

If `lastTradePrice == 0` (no trades), strategy cannot open copy capital / executeCopy reverts `NO_MARK`.

**Strategy struct:**

```text
Strategy {
  owner,                    // admin of strategy (not fill trader)
  strategyVault,            // immutable trader address
  marketId,                 // single market
  creatorFeeBpsDefault,
  maxTotalCopiedCapital,
  isOpen, openedAt,         // 72h cooling
  minFollowerIn
}
```

### 11.2 Allocation state machine

```mermaid
stateDiagram-v2
  [*] --> Active: allocate
  Active --> Active: executeCopy IOC fill
  Active --> Paused: user/pause/drawdown/dailyLoss
  Paused --> Active: user unpause if limits OK
  Active --> Closing: beginClose
  Paused --> Closing: beginClose
  Closing --> Closed: inventory flat + fees settled
  Closed --> [*]: withdrawAvailable
  Active --> Closed: withdraw if flat
```

**Per-allocation storage:**

```text
Allocation {
  follower, strategyId,
  quoteFree,              // withdrawable quote (never includes creator fees)
  quoteReserved,          // reserved for in-flight IOC (usually 0 between txs)
  baseUnits,              // net long base (MVP >= 0)
  lotHead, lotCount,      // FIFO lots max 32
  hwmEquityQuote,
  dayId, dayRealizedPnl,
  maxPerTrade, maxDailyLoss, maxSlippageBps, stopOnDrawdownBps,
  maxOpenNotional,
  creatorFeeBps,          // immutable snapshot
  paused, closeMode,
  realizedProfitLifetimeTotal
  // NO pendingCreatorFees balance withdrawable by follower — see §11.8
}
```

### 11.3 Capital path CTV ↔ AssetVault ↔ OrderBook (NORMATIVE)

**Invariant `invariant_ctvAllocationSolvency`:**

```text
AssetVault.free[CTV][quote]
  + AssetVault.reserved[CTV][quote]
  + AssetVault.claimable[CTV][quote]
  == Σ_alloc (quoteFree + quoteReserved + quoteClaimable_alloc)
     + CTV transient ops buffer (MUST be 0 at rest)

AssetVault.free[CTV][base] + reserved + claimable
  == Σ_alloc (baseFree_alloc + baseReserved + baseClaimable)
     // MVP: track base primarily as baseUnits inventory; claimable base rare for IOC-long style
```

CTV is a **single pooled** AssetVault user; per-allocation ledgers are strict internal accounting. Any `executeCopy`/`realize`/`withdraw` updates both.

```mermaid
sequenceDiagram
  participant F as Follower
  participant CTV as CopyTradingVault
  participant AV as AssetVault
  participant OB as OrderBook
  participant FR as FeeRouter

  Note over F,FR: allocate
  F->>CTV: allocate(strategyId, capital, risk…)
  CTV->>AV: deposit on behalf / pull token then deposit(CTV)
  AV-->>CTV: free[CTV][quote] += capital
  CTV->>CTV: alloc.quoteFree += capital

  Note over F,FR: executeCopy buy (IOC)
  CTV->>AV: reserve(CTV, quote, notional+feeBound)
  CTV->>CTV: alloc.quoteFree -=; quoteReserved +=
  CTV->>OB: placeIoc(buy, …) msg.sender=CTV
  OB->>AV: settleFill(maker, CTV=taker, …)
  Note over AV: taker free base++; reserved quote--; fees; maker claimable++
  CTV->>CTV: quoteReserved→0 remainder free; baseUnits++; open lot; emit CopyExecuted

  Note over F,FR: withdrawAvailable
  F->>CTV: withdrawAvailable(id, amount)
  CTV->>CTV: require amount <= alloc.quoteFree; require baseUnits==0
  CTV->>AV: withdraw to follower (debit free[CTV])
```

**Fees on child IOC:** `settleFill` user = **CTV**; CTV then attributes fee drag to the allocation’s cost basis / quoteFree (same as any taker fee reducing free quote).

### 11.4 Functions (MUST)

| Function | Caller | Effect |
|----------|--------|--------|
| `createStrategy` | leader | Deploy StrategyVault; bind strategyId; start cooling |
| `setStrategyOpen(bool)` | owner | Gate new capital |
| `StrategyVault.deposit/withdraw/place*` | leader | Trade as vault identity |
| `allocate` | follower | Pull funds → AV free[CTV]; alloc.quoteFree; freeze fee bps |
| `increaseAllocation` | follower | Add capital |
| `setRiskParams` | follower | Tighten always; loosen only if flat |
| `pauseAllocation` / `unpause` | follower | Blocks new copies |
| `executeCopy` / `executeCopyBatch` | **EXECUTOR only** | Attest fill; IOC; update lots |
| `realize` / `reduceInventory` | **follower only** | IOC sell; FIFO; creator fee to FeeRouter |
| `withdrawAvailable` | **follower only** | Quote free out if flat base |
| `emergencyExit` | **follower only** | Flatten via IOC then withdraw path |
| `beginClose` | follower | Enter Closing; optional |

**NORMATIVE authority (Rev 3):** Keeper/EXECUTOR **MUST NOT** call `realize` or `emergencyExit`. Auto-flatten is **out of scope** for V1 public copy; follower-signed EIP-712 intents MAY be added later with on-chain minOut bounds—not free executor `minQuoteOut`.

### 11.5 Child order policy V1

- Marketable **IOC only**; no resting copy orders.
- At most one in-flight execution per allocation (reentrancy lock).

### 11.6 Fill attestation

`executeCopy` MUST:

1. Require `fillCommit[sourceFillId]` present (not pruned).
2. Verify calldata `FillCalldata` hashes to commitment (§8.11).
3. Require `f.trader == strategy.strategyVault` (not bare owner EOA).
4. Require `f.marketId == strategy.marketId`.
5. Require age ≤ `MAX_COPY_AGE` (60s).
6. Set `executed[allocationId][sourceFillId] = true` before external calls.
7. Size and `placeIoc` as CTV.

### 11.7 Buy vs sell copy & insufficient base (NORMATIVE)

| Leader fill | Follower action |
|-------------|-----------------|
| Buy / add long | IOC buy up to caps; open/extend lots |
| Sell / reduce long | IOC sell with `unitAmount ≤ allocation.baseUnits` (lot/lot-size rounded down) |

If required proportional sell size `> baseUnits`:

- **Economic skip** `INSUFFICIENT_BASE` (batch: skip allocation, do not revert whole batch).
- Partial sell copy **allowed**: `unitAmount = min(desired, baseUnits)` if `baseUnits > 0` and ≥ min lot; else skip.
- When `baseUnits == 0`, sells always `INSUFFICIENT_BASE` (no shorting).
- Fidelity metrics count intended sell notional as structural under-copy.

**Optional product:** Public beta MAY set `copyBuysOnly=true` (only mirror leader buys). Default **false** for Mode B; Mode A always trades full pool inventory (no per-user INSUFFICIENT_BASE).

### 11.0A StrategyPool Mode A — O(1) copy (NORMATIVE default) — Rev 4

**Problem Mode B cannot solve:** even with netting into one IOC, **updating \(F\) allocation ledgers** is \(\Theta(F)\) gas. At \(F = 10^5\)–\(10^9\) that is impossible on any L1.

**Solution:** Followers buy **shares** of a strategy-controlled pool. Leader trading moves **pool inventory** once. Share price (NAV) updates from pool AssetVault balances — **no per-follower touch on trade**.

```text
User deposit  → StrategyPool.deposit(assets) → mint shares
                credits AssetVault.free[poolVault][quote]
Leader trade  → StrategyVault or PoolVault places on OrderBook (1 place/match path)
                inventory of pool changes; NAV_per_share changes for ALL shareholders
User withdraw → StrategyPool.redeem(shares) → assets from free (subject to liquidity)
```

**Architecture choice (NORMATIVE KD48):**

- Each open strategy has:
  - `StrategyVault` — leader’s **own** capital (skin in the game; separate).
  - `StrategyPool` — followers’ **pooled** capital; `poolVault` address is the trader for pool orders **or** pool funds are co-managed only via leader-signed trades that specify `source = POOL`.
- **Preferred simpler model:** Leader’s public copyable book is **only** the StrategyPool vault. Leader “skin” is min deposit of own shares (skin-in-game requirement: `leaderShares ≥ minSkinBps * totalShares`). Leader places all copyable orders **as `poolVault`**. Private non-copyable trading uses a separate non-listed vault (not on leaderboard as copyable).

**Gas:**

| Action | On-chain cost |
|--------|----------------|
| deposit/mint | O(1) — share math + transfer |
| redeem | O(1) — if free liquidity; else queue |
| leader place/match | O(1) in \(F\) — same as any single trader |
| creator fee | Performance fee on **NAV high-water** (pool-level), not per follower FIFO |

**Pool risk (honest product):** All depositors share one risk profile. Per-user `maxPerTrade` is **not** expressible without Mode B. UI: “You share risk with the pool.” Optional off-chain “alerts if drawdown > X” only.

**Creator fee Mode A:** Crystallize on redeem and/or periodic epoch using **pool HWM** (standard vault performance fee). Same incentive: fee only on profit above HWM. **No O(F) fee loops.**

**Liquidity / bank run:** Large redeems when inventory is in base: `redeem` converts via IOC sell up to `maxRedeemSlippage` or enters `RedeemQueue` (async, keeper-assisted) — still O(batch of redeemers) not O(all depositors).

**Attestation / verified copy PnL:** Pool NAV series + deposit/redeem events are on-chain; share cards use `proof_type=pool_nav`.

**Mode A is the only path compatible with “billions of users copying.”** Mode B is a niche for whales who need custom on-chain caps.

### 11.0B Mode B netting (when custom alloc used)

When Mode B is enabled (≤256 allocs):

1. Keeper **MUST** prefer `executeCopyNet(strategyId, sourceFillId, FillCalldata)`:
   - Compute sizes off-chain for eligible allocs.
   - Place **one** aggregated IOC for \(\sum q_f\).
   - Pro-rata distribute fills to allocations **in the same tx** (loop ≤ 256 — gas-bounded).
2. If gas would exceed block budget, split into shards of ≤ 64 allocs with deterministic shard id (still O(shards) ≪ O(unbounded F)).

Never place N separate IOCs for N followers on the same leader fill.

### 11.8 Proportional sizing (best-effort) — Mode B only

\[
q_f = \min(
  q_t \cdot E_f / E_t,\ 
  maxPerTrade,\ 
  remainingDailyLossBudget,\ 
  maxOpenNotional - currentOpenNotional,\ 
  quoteFree\ \text{(buys) or base inventory\ (sells)},\ 
  maxCopyOfBookDepth
)
\]

- \(E_f\): `quoteFree + quoteReserved + quoteClaimable + baseUnits*markDown − 0` (creator fees never in equity as follower asset—already paid out).
- \(E_t\): `StrategyVault.equityQuote()` §11.1 only.

### 11.9 On-chain risk checks

Before IOC: not paused; fill attested; notional/base caps; daily loss; HWM drawdown → auto-pause; slippage minOut/maxIn; min lot; sell ≤ baseUnits.

HWM updates when equity increases after fill using markDown valuation.

### 11.10 Creator fee (NORMATIVE segregation)

On profitable `realize` / inventory reduce (follower-only):

1. Compute `profit` and `creatorFee = floor(profit * creatorFeeBps / 10000)`.
2. **Immediately** `FeeRouter.accrueCreatorProfitFee(creator, quote, creatorFee)` and move tokens: debit CTV free quote / allocation so fee **never** enters `alloc.quoteFree`.
3. Remainder proceeds → `alloc.quoteFree`.
4. **No** `pendingCreatorFees` withdrawable by follower. If accrue fails, whole realize reverts (atomic).

`withdrawAvailable(amount)` requires `amount ≤ alloc.quoteFree` and `baseUnits == 0` and no quoteReserved.

Tests: `test_withdraw_cannot_take_creatorFees`, `test_realize_fee_to_feeRouter`.

### 11.11 Multi-level IOC aggregation (NORMATIVE)

`placeIoc` may match up to `maxLevels` (L1 default 5) → **multiple** `OrderMatched` / fill commitments in one tx.

| Surface | Rule |
|---------|------|
| OrderBook `placeIoc` return | `(uint256 filledUnits, uint256 firstFillId, uint256 lastFillId)` |
| CTV accounting | Sum `baseDelta`, `quoteSpent`, fees across all child fills in the tx |
| `CopyExecuted` | **Once** per `(allocationId, sourceFillId)` with **totals**; `childFillId` = `firstFillId`; emit `CopyExecutedFill(allocationId, sourceFillId, childFillId, …)` **per** child fill for indexer |

Lot updates use aggregate base/quote for the source leader fill’s copy.

### 11.12 Copy MEV / toxic flow

Unchanged intent: `copyMakerFillsOnly` default true; depth cap; delay; private relay for public L3; per-strategy gas budget; risk label lag MEV.

### 11.13 Failure / retry / fidelity

| Code | Class | Retry |
|------|-------|-------|
| `RISK_*`, `MIN_LOT`, `PAUSED`, `DEPTH`, `INSUFFICIENT_BASE` | economic | no |
| `SLIPPAGE`, `GAS` | transient | yes |
| `KEEPER_TIMEOUT`, `FILL_EXPIRED` | structural | no |
| `REVERT_UNKNOWN` | dead-letter | manual |

Fidelity % = executed / intended over 7d; UI separates structural (incl. INSUFFICIENT_BASE) vs outage.

### 11.14 Why Option B (keeper) for Mode B; why Mode A exists

- **Fully on-chain per-follower copy (old Option A)** griefs gas as \(F\) grows — rejected for viral scale.
- **Keeper per-follower IOC (Rev 3)** still \(\Theta(F)\) SSTORE — OK only with **hard cap 256**.
- **StrategyPool Mode A** is the only design where \(F \to 10^9\) does not increase per-trade gas.

### 11.15 Scale SLOs for copy

| Metric | Mode A | Mode B |
|--------|--------|--------|
| Gas / leader fill attributable to copy | **0 extra** if leader already trades pool (or +1 net IOC if mirror from private vault — avoid) | ≤ 64 allocs/shard × ~15–25k SSTORE budget |
| Max depositors | Unbounded | N/A (alloc slots) |
| Max custom allocs | N/A | 64 default / 256 hard |
| User cost to “copy” | 1 deposit tx | 1 allocate tx + future share of batch gas if protocol doesn’t sponsor |

**KD49:** Protocol **MUST NOT** sponsor unbounded per-follower Mode B gas. Mode B batch gas paid by keeper budget with **per-strategy daily gas cap**; excess → economic skip `GAS_BUDGET`.

---

## 12. Reputation & Leaderboard

### 12.1 Metrics

Realized/unrealized PnL, MDD, win rate, volume, copied capital, follower PnL, fees. Unrealized mark: **TWAP mid** (last K trades, winsorize 5/95), never single touch mid alone.

### 12.2 Score v1

As Rev 1 Sortino/Sharpe blend with drawdown penalty and confidence \(C\), plus:

- **Half-life:** exponential weight on returns, half-life **30 days**.
- **Universe for z-score:** addresses with \(C≥0.5\) and not paused/banned in epoch; epoch = 15m recompute window membership snapshot.
- **\(B_f\) follower bonus:** **removed for L1–L3** (was collusion vector). Revisit L4 capped at ±0.02 if organic.

### 12.3 Anti-gaming (normative spec)

| Control | Definition |
|---------|------------|
| Self-trade | On-chain STP same trader id; fills with maker==taker excluded from score volume/PnL |
| Wash heuristic | `counterparty_hhi = Σ (v_c / V)^2` over counterparties; if HHI > 0.35 over 7d, volume weight *= 0.25 |
| Profile graph | Optional: wallets linked to same profile share STP off-chain for scoring only |
| Funded-by | **Not** used in v1 score (too error-prone). Documented as research |
| Copy-internal volume | Follower copy fills **do not** count toward leader volume/score |
| OTC transfer | External ERC20 transfers adjust Dietz flows; not returns |
| Min notional | Fills < min notional excluded from win rate |
| Verified chrome | Finalized tier + min notional aggregate |

**Red-team:** fixtures in `services/api/internal/business/leaderboard/testdata` for wash patterns.

### 12.4 Cadence

Equity snapshots continuous; full rank 15m; daily materialization. Staleness badge if epoch age > 20m.

---

## 13. Social Layer (L2)

### 13.1 Features

Follow, posts ≤500 chars, optional image, optional proof, likes, bio/handle, notifications.

### 13.2 Proof validation

API validates against indexer; sets `proof_status` + `verification_tier`. Green only if `finalized` or `rpc_matched`.

### 13.3 Feed

Chronological follows; discovery injection only for **Top**-eligible verified wins (not New lottery).

### 13.4 Moderation

Report/hide; 30 posts/day; T&S SLA 24h P1; financial Verified chrome requires proof.

---

## 14. Backend Services Architecture

### 14.1 Modular monolith (LP-1.0 always-on vs flag-off)

| Binary | LP-1.0 | Role |
|--------|--------|------|
| `cmd/api` | **Required** | Public HTTP `/v1/*`, admin `/v1/admin/*`, health |
| `cmd/indexer` | **Required** | Chain → PG → NATS `CHAIN.*` |
| `cmd/leaderboard` | **Required** | Score worker from fills |
| `cmd/keeper` | Ship **disabled** | Mode A redeem queue / Mode B later |
| `cmd/notifier` | Ship **disabled** | Push/email later |
| `cmd/migrate` | **Required** | SQL migrations |

Layering: `handlers → business → repository` (+ `chain` for reads/abis). Prefer Frame-style abstractions if Frame is adopted; otherwise thin interfaces for DB/cache/queue so Frame can be swapped in without API changes.

### 14.2 Indexer (launch-critical)

- Cursor `(block, logIndex)`; idempotent `(tx_hash, log_index)`
- Reorg depth **N=10**; `finalized` flag
- Green badges only on finalized
- **Launch requirement:** vault solvency reconciler vs ERC20 `balanceOf`
- Rebuild runbook: `docs/runbooks/indexer-rebuild.md`
- Degraded mode: `GET /v1/system/status` → `metrics_degraded=true`
- **Extension:** indexer plugin table `event_handlers` maps `topic0` → handler name; unknown events → `chain_events_raw` (never drop)

### 14.3 API groups (all routes registered day one)

| Group | Live LP-1.0 | Extension |
|-------|-------------|-----------|
| `/v1/auth/*` | Live | — |
| `/v1/markets/*`, `/v1/book/*` | Live | multi-market ready |
| `/v1/portfolio/*` | Live | — |
| `/v1/traders/*`, `/v1/leaderboard/*` | Live | — |
| `/v1/system/*` | Live | — |
| `/v1/tx/*` | Live (suggested calldata) | paymaster later |
| `/v1/social/*` | **501 + flag** | L2 |
| `/v1/copy/*` | **501 + flag** | L3 |
| `/v1/referrals/*` | **501 + flag** | L4 |
| `/v1/admin/*` | Live (mTLS / allowlist) | — |
| `/v1/webhooks/*` | Stub register | partner integrations |
| `/v1/ext/*` | Plugin dispatch | third-party / internal modules |

### 14.4 Auth

- SIWE for sessions (`POST /v1/auth/siwe/{nonce,verify}`)
- EIP-712 domain: `name=SocialTrader`, `version=1`, `chainId`, `verifyingContract=ProfileRegistry`
- Session TTL 7d refresh; **no fund movement via session cookie**
- Admin: separate JWT or mTLS service account

### 14.5 NATS streams (create day one)

| Stream | Subjects | Consumers |
|--------|----------|-----------|
| `CHAIN` | `chain.block.`, `chain.fill.`, `chain.orders.`, `chain.vault.` | indexer fanout, leaderboard, keeper, webhooks |
| `SOCIAL` | `social.` | notifier (later) |
| `SYS` | `sys.flags.`, `sys.degraded.`, `sys.alerts.` | api, admin |
| `EXT` | `ext.` | extension workers |

### 14.6 Keeper backlog policy (L3; binary present LP-1.0)

- Config `KEEPER_ENABLED=false` until L3
- When on: skip fills older than `MAX_COPY_AGE`; JetStream replay from last ack
- RPO/RTO: Postgres RPO ≤ 5m; API RTO ≤ 1h; indexer rebuild documented

### 14.7 Extension registry (backend — day one)

```text
internal/ext/Registry
  Register(name string, hook Hook)
  Invoke(ctx, name, payload) (result, err)  // no-op or ErrDisabled if not registered
```

Built-in hooks (no-op until implemented):

| Hook name | When | LP-1.0 |
|-----------|------|--------|
| `after_fill_indexed` | fill row written | leaderboard only |
| `after_deposit_indexed` | vault deposit | metrics |
| `social_proof_validate` | post create | disabled |
| `copy_eligibility` | copy allocate | disabled |
| `referral_bind` | first deposit | disabled (or no-op record) |
| `webhook_dispatch` | any CHAIN event | optional |

### 14.8 Suggested-tx API (non-custodial extensibility)

Clients **never** send private keys to API. Trading UX:

1. `POST /v1/tx/prepare` with intent (`deposit`, `place_limit`, `cancel`, `claim`, …)
2. API returns `{ to, data, value, chainId, gasEstimate, description }`
3. Wallet signs/sends
4. `POST /v1/tx/track` with `txHash` for indexing wait

Paymaster / sponsored gas later plugs into `prepare` via flag `gas_sponsorship` without new client flows.

---

## 15. Client Apps

### 15.1 Flutter (LP-1.0 primary)

**Live screens:** Connect wallet → Deposit → Trade (book, place limit/IOC, cancel, claim) → Portfolio → Leaderboard → Public trader profile → System status banner (degraded).

**Gated routes (present, feature-flagged):** Social feed, Follow, Copy strategy, Referrals. Router entries exist; flag off → “Coming soon” sheet, not missing routes.

**Day-one client extension points:**

| Extension | Mechanism |
|-----------|-----------|
| Feature flags | `GET /v1/system/flags` polled / WS; local override for dev |
| Remote config | `min_app_version`, `maintenance_mode`, `tvl_banner` |
| Deep links | `socialtrader://trader/{address}`, `.../market/{id}`, `.../tx/{hash}` |
| Analytics sink | interface `Analytics.log(event)` — no-op or OTel |
| Chain switch | config-driven RPC + chainId (testnet/mainnet) |

### 15.2 Web / admin

- **LP-1.0:** thin `apps/admin` (pause market, set TVL cap, toggle flags) — can be Flutter web or simple Next internal.
- Public Next.js SEO: L4; monorepo folder reserved.

### 15.3 Wallets

WalletConnect v2 first; ABI + addresses from `packages/abis`. Embedded wallet behind flag later (`wallet_embedded`).

---

## 16. Smart Contract Interfaces (NORMATIVE core)

Illustrative code must match these semantics; names MAY change slightly but capabilities MUST exist.

### 16.1 MarketRegistry

```solidity
struct MarketConfig {
    address base;
    address quote;
    address orderBook;
    uint16 tickPolicyId;
    uint64 lotSize;
    uint64 minNotional;
    uint16 takerFeeBps;
    uint16 makerFeeBps;
    bool active;
    uint256 tvlCapQuote; // 0 = unlimited
}

interface IMarketRegistry {
    function getMarket(bytes32 marketId) external view returns (MarketConfig memory);
    function setMarketActive(bytes32 marketId, bool active) external;
    function setTvlCap(bytes32 marketId, uint256 capQuote) external;
    function setFeeBps(bytes32 marketId, uint16 takerBps, uint16 makerBps) external; // enforces caps
}
```

### 16.2 OrderBook + fills

```solidity
struct FillHeader {
    uint256 fillId;
    bytes32 marketId;
    address trader;      // msg.sender at place — StrategyVault or EOA or CTV
    address maker;
    address taker;
    uint256 makerOrderId;
    bool takerIsBuy;
    uint16 tick;
    uint64 unitAmount;
    uint64 timestamp;
    uint64 blockNumber;
}

struct FillCalldata {
    // fields hashed into fillCommit — supplied by executor on executeCopy
    uint256 fillId;
    bytes32 marketId;
    address trader;
    bool isBuy;          // leader side (trader's side)
    uint16 tick;
    uint64 unitAmount;
    uint64 timestamp;
    uint64 blockNumber;
}

interface IOrderBook {
    event OrderPlaced(bytes32 indexed marketId, uint256 indexed orderId, address indexed trader,
        bool isBid, uint16 tick, uint64 unitAmount);
    event OrderMatched(
        bytes32 indexed marketId,
        uint256 indexed fillId,
        address maker,
        address indexed taker,
        uint256 makerOrderId,
        bool takerIsBuy,
        uint16 tick,
        uint64 unitAmount,
        uint256 notionalQuote,
        uint256 takerFeeQuote,
        uint256 makerFeeQuote
    );
    event OrderCanceled(bytes32 indexed marketId, uint256 indexed orderId, uint64 remainingUnits);
    event OrderClaimed(bytes32 indexed marketId, uint256 indexed orderId, address indexed trader,
        uint64 claimedUnits, uint256 baseOut, uint256 quoteOut);
    event FillCommitment(uint256 indexed fillId, bytes32 commit, address trader, uint64 timestamp);
    event FillPruned(uint256 indexed fillId);

    function placeLimit(bool isBid, uint16 tick, uint64 unitAmount, uint256 maxInOrMinOut)
        external returns (uint256 orderId);

    /// @return filledUnits aggregate; firstFillId/lastFillId for multi-level IOC
    function placeIoc(bool isBuy, uint64 unitAmount, uint256 maxInOrMinOut, uint8 maxLevels)
        external returns (uint256 filledUnits, uint256 firstFillId, uint256 lastFillId);

    function cancel(uint256 orderId) external;
    function cancelAll(bytes32 marketId) external;
    function claim(uint256 orderId) external;

    function getFillHeader(uint256 fillId) external view returns (FillHeader memory);
    function fillCommit(uint256 fillId) external view returns (bytes32);
    function pruneFill(uint256 fillId) external;
    function lastTradePrice(bytes32 marketId) external view returns (uint256 priceX18);
    function setFillCommitmentsEnabled(bool enabled) external; // admin; on for L3 markets
    function pauseMatching(bool) external;

    /// @dev Day-one extensibility: optional hook after match (gas-bounded; MUST be no-op if unset)
    function setMatchHook(address hook) external; // admin; IMatchHook
}
```

**L1:** `fillCommitmentsEnabled=false` by default (event-only). **L3:** enable before public copy.

### 16.0 Day-one protocol hooks (NORMATIVE)

```solidity
interface IMatchHook {
    /// @dev Called after settleFill; MUST NOT revert market critically —
    /// implementation SHOULD catch and emit HookFailed. Gas stipend limited.
    function onMatch(bytes32 marketId, uint256 fillId, bytes calldata context) external;
}

interface IDepositHook {
    function onDeposit(address user, address token, uint256 amount) external;
}

interface IFeeHook {
    function onFeeAccrued(bytes32 marketId, address token, uint256 amount, uint8 feeType) external;
}

interface IFeatureGate {
    function enabled(bytes32 featureId) external view returns (bool);
}
```

| Feature id (bytes32) | Default LP-1.0 |
|----------------------|----------------|
| `FEATURE_MATCHING` | true |
| `FEATURE_FILL_COMMIT` | false |
| `FEATURE_STRATEGY_POOL` | false |
| `FEATURE_COPY_MODE_B` | false |
| `FEATURE_REFERRALS` | false |
| `FEATURE_POINTS` | false |

Deploy `FeatureGate` + set hooks to `address(0)` or `NoopHook`. Enabling features is **config**, not a redeploy of OrderBook.

### 16.3 AssetVault (three-bucket)

```solidity
interface IAssetVault {
    event Deposited(address indexed user, address indexed token, uint256 amount);
    event Withdrawn(address indexed user, address indexed token, uint256 amount);
    event Reserved(address indexed user, address indexed token, uint256 amount, address indexed operator);
    event Released(address indexed user, address indexed token, uint256 amount, address indexed operator);
    event ClaimableCredited(address indexed user, address indexed token, uint256 amount);
    event ClaimedToFree(address indexed user, address indexed token, uint256 amount);
    event Settled(
        address indexed maker, address indexed taker, bytes32 marketId,
        int256 makerFreeBase, int256 makerFreeQuote, int256 makerReservedBase, int256 makerReservedQuote,
        int256 makerClaimableBase, int256 makerClaimableQuote,
        int256 takerFreeBase, int256 takerFreeQuote, int256 takerReservedBase, int256 takerReservedQuote,
        uint256 feeQuote
    );

    function deposit(address token, uint256 amount) external;
    function withdraw(address token, uint256 amount) external; // free only
    function balanceOf(address user, address token) external view
        returns (uint256 free, uint256 reserved, uint256 claimable);

    function reserve(address user, address token, uint256 amount) external;
    function release(address user, address token, uint256 amount) external;

    /// @dev Lazy maker claim: maker proceeds → claimable; taker fills eager free; fees → protocolFees
    function settleFill(
        address maker, address taker,
        address base, address quote,
        uint256 baseAmount, uint256 quoteAmount,
        bool takerIsBuy,
        uint256 takerFeeQuote, uint256 makerFeeQuote,
        address feeRouter
    ) external;

    function claimToFree(address user, address token, uint256 amount) external; // only OrderBook

    function setTvlCap(address token, uint256 cap) external;
    function pause(bool depositsPaused, bool withdrawPaused, bool claimToFreePaused) external;
}
```

### 16.4 StrategyVault + CopyTradingVault

```solidity
interface IStrategyVault {
    function strategyId() external view returns (bytes32);
    function owner() external view returns (address);
    function marketId() external view returns (bytes32);
    function deposit(address token, uint256 amount) external;
    function withdraw(address token, uint256 amount) external;
    function placeLimit(bool isBid, uint16 tick, uint64 unitAmount, uint256 lim) external returns (uint256);
    function placeIoc(bool isBuy, uint64 unitAmount, uint256 lim, uint8 maxLevels)
        external returns (uint256 filledUnits, uint256 firstFillId, uint256 lastFillId);
    function cancel(uint256 orderId) external;
    function claim(uint256 orderId) external;
    function equityQuote() external view returns (uint256);
}

interface ICopyTradingVault {
    event StrategyCreated(bytes32 indexed strategyId, address indexed owner, address strategyVault, bytes32 marketId);
    event AllocationCreated(bytes32 indexed allocationId, address indexed follower, bytes32 strategyId, uint16 creatorFeeBps);
    event CopyExecuted(
        bytes32 indexed allocationId,
        uint256 indexed sourceFillId,
        uint256 firstChildFillId,
        uint256 lastChildFillId,
        uint256 notionalQuote,
        int256 baseDelta
    );
    event CopyExecutedFill(bytes32 indexed allocationId, uint256 indexed sourceFillId, uint256 childFillId,
        uint64 unitAmount, uint256 notionalQuote);
    event Realized(bytes32 indexed allocationId, uint256 profit, uint256 creatorFee);
    event AllocationPaused(bytes32 indexed allocationId, bytes32 reason);
    event Withdrawn(bytes32 indexed allocationId, address follower, uint256 amount);

    function createStrategy(bytes32 marketId, uint16 creatorFeeBpsDefault, uint256 maxTotalCopiedCapital)
        external returns (bytes32 strategyId, address strategyVault);
    function allocate(bytes32 strategyId, uint256 capital, uint256 maxPerTrade, uint256 maxDailyLoss,
        uint16 maxSlippageBps, uint16 stopOnDrawdownBps, uint256 maxOpenNotional) external returns (bytes32);
    function increaseAllocation(bytes32 allocationId, uint256 amount) external;
    function setRiskParams(bytes32 allocationId, uint256 maxPerTrade, uint256 maxDailyLoss,
        uint16 maxSlippageBps, uint16 stopOnDrawdownBps, uint256 maxOpenNotional) external;
    function pauseAllocation(bytes32 allocationId) external;

    function executeCopy(
        bytes32 allocationId,
        uint256 sourceFillId,
        FillCalldata calldata fill,
        uint64 unitAmount,
        uint256 minOutOrMaxIn
    ) external; // onlyExecutor

    function executeCopyBatch(
        bytes32[] calldata allocationIds,
        uint256 sourceFillId,
        FillCalldata calldata fill,
        uint64[] calldata unitAmounts,
        uint256[] calldata limits
    ) external; // onlyExecutor; per-id economic skips do not revert batch

    function realize(bytes32 allocationId, uint64 baseUnits, uint256 minQuoteOut) external; // onlyFollower
    function withdrawAvailable(bytes32 allocationId, uint256 amount) external; // onlyFollower
    function emergencyExit(bytes32 allocationId, uint256 minQuoteOut) external; // onlyFollower
}
```

### 16.5 TraderProfileRegistry

```solidity
interface ITraderProfileRegistry {
    function register(string calldata handle, string calldata metadataURI) external returns (bytes32 profileId);
    /// @dev EIP-712 LinkWallet(profileId, wallet, nonce, deadline)
    function linkWallet(bytes32 profileId, address wallet, uint256 nonce, uint256 deadline, bytes calldata sig) external;
}
```

### 16.6 FeeRouter + Referral (unified)

```solidity
interface IFeeRouter {
    function onFill(bytes32 marketId, address taker, address maker, address quoteToken,
        uint256 notionalQuote, uint16 takerFeeBps, uint16 makerFeeBps, address referrer) external;
    function accrueCreatorProfitFee(address creator, address token, uint256 feeAmount) external;
    function claimProtocol(address token) external;
    function claimCreator(address token) external;
    function claimReferral(address token) external;
}

interface IReferralRegistry {
    function setReferrerOnFirstDeposit(address user, address referrer) external; // only vault
    function referrerOf(address user) external view returns (address);
}
```

### 16.7 Access control

UUPS + 24–48h timelock; roles ADMIN, PAUSER, FEE_ADMIN, EXECUTOR, MARKET, TVL_ADMIN. Multisig 3/5.

### 16.8 FeeM snippet

Historical selfRegister target — **re-verify** before deploy. `registerMe(projectId)` on implementations/proxies via script.

---

## 17. API / Interface Changes

| Method | Path | Tier |
|--------|------|------|
| POST | `/v1/auth/siwe/*` | L1 |
| GET | `/v1/markets`, `/book`, `/trades` | L1 |
| GET | `/v1/portfolio/{address}` | L1 |
| GET | `/v1/traders/{handle}` | L1 |
| GET | `/v1/leaderboard` | L1 |
| GET | `/v1/system/status` | L1 — lag, degraded, verification defaults |
| POST/GET | `/v1/social/*` | L2 |
| GET/POST | `/v1/copy/*` | L3 |
| GET | `/v1/referrals/me` | L4 |
| WS | `/v1/ws` | L1 |

Money writes = wallet txs; API may return **suggested calldata** with explicit disclaimer (never auto-broadcast).

---

## 18. Data Model Changes

### 18.1 Principles

- Money entities 1:1 with chain; JSONB only for metadata.
- Migrations: **chain event tables first**, social second.
- PKs: `BYTEA` for address/bytes32; `NUMERIC` for uint256 ids.

### 18.2 Core tables (expanded)

```sql
-- sessions & auth
CREATE TABLE sessions (
  session_id UUID PRIMARY KEY,
  address BYTEA NOT NULL,
  created_at TIMESTAMPTZ NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE wallets (
  address BYTEA PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE trader_profiles (
  profile_id UUID PRIMARY KEY,
  onchain_profile_id BYTEA UNIQUE,
  primary_address BYTEA NOT NULL UNIQUE,
  handle CITEXT NOT NULL UNIQUE,
  bio TEXT,
  avatar_url TEXT,
  registered_block BIGINT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE markets (
  market_id BYTEA PRIMARY KEY,
  base_token BYTEA NOT NULL,
  quote_token BYTEA NOT NULL,
  tick_policy JSONB NOT NULL,
  status TEXT NOT NULL
);

CREATE TABLE vault_ledger (
  id BIGSERIAL PRIMARY KEY,
  user_address BYTEA NOT NULL,
  token BYTEA NOT NULL,
  kind TEXT NOT NULL, -- deposit|withdraw|reserve|release|settle
  amount NUMERIC NOT NULL,
  free_after NUMERIC NOT NULL,
  reserved_after NUMERIC NOT NULL,
  tx_hash BYTEA NOT NULL,
  log_index INT NOT NULL,
  block_number BIGINT NOT NULL,
  finalized BOOLEAN NOT NULL DEFAULT false,
  UNIQUE(tx_hash, log_index)
);

CREATE TABLE orders (
  order_id NUMERIC PRIMARY KEY,
  market_id BYTEA NOT NULL,
  trader BYTEA NOT NULL,
  is_bid BOOLEAN NOT NULL,
  tick INT NOT NULL,
  unit_amount NUMERIC NOT NULL,
  remaining NUMERIC NOT NULL,
  status TEXT NOT NULL,
  tx_hash BYTEA,
  block_number BIGINT NOT NULL,
  log_index INT NOT NULL,
  finalized BOOLEAN NOT NULL DEFAULT false,
  UNIQUE(tx_hash, log_index)
);

CREATE TABLE fills (
  fill_id NUMERIC PRIMARY KEY,
  market_id BYTEA NOT NULL,
  maker BYTEA NOT NULL,
  taker BYTEA NOT NULL,
  maker_order_id NUMERIC,
  taker_is_buy BOOLEAN NOT NULL,
  is_maker_for_trader BOOLEAN, -- projection helper
  tick INT NOT NULL,
  unit_amount NUMERIC NOT NULL,
  notional_quote NUMERIC NOT NULL,
  taker_fee_quote NUMERIC NOT NULL DEFAULT 0,
  maker_fee_quote NUMERIC NOT NULL DEFAULT 0,
  price NUMERIC NOT NULL,
  block_number BIGINT NOT NULL,
  block_time TIMESTAMPTZ NOT NULL,
  tx_hash BYTEA NOT NULL,
  log_index INT NOT NULL,
  finalized BOOLEAN NOT NULL DEFAULT false,
  UNIQUE(tx_hash, log_index)
);

CREATE TABLE claimables (
  order_id NUMERIC PRIMARY KEY,
  trader BYTEA NOT NULL,
  base_claimable NUMERIC NOT NULL DEFAULT 0,
  quote_claimable NUMERIC NOT NULL DEFAULT 0,
  claimed BOOLEAN NOT NULL DEFAULT false
);

CREATE TABLE positions (
  owner BYTEA NOT NULL, -- eoa or allocation id namespace
  owner_kind TEXT NOT NULL, -- trader|allocation
  market_id BYTEA NOT NULL,
  base_units NUMERIC NOT NULL,
  cost_quote NUMERIC NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (owner_kind, owner, market_id)
);

CREATE TABLE inventory_lots (
  lot_id BIGSERIAL PRIMARY KEY,
  allocation_id BYTEA NOT NULL,
  base_units NUMERIC NOT NULL,
  cost_quote NUMERIC NOT NULL,
  fee_quote NUMERIC NOT NULL DEFAULT 0,
  opened_block BIGINT NOT NULL,
  open BOOLEAN NOT NULL DEFAULT true
);

CREATE TABLE follows (
  follower_profile UUID NOT NULL,
  followee_profile UUID NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (follower_profile, followee_profile)
);

CREATE TABLE posts (
  post_id UUID PRIMARY KEY,
  author_profile UUID NOT NULL,
  body TEXT NOT NULL,
  proof JSONB,
  proof_status TEXT NOT NULL DEFAULT 'none',
  verification_tier TEXT NOT NULL DEFAULT 'unverified',
  hidden BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE proof_audit_log (
  id BIGSERIAL PRIMARY KEY,
  post_id UUID,
  checked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  result TEXT NOT NULL,
  details JSONB
);

CREATE TABLE copy_strategies (
  strategy_id BYTEA PRIMARY KEY,
  owner_address BYTEA NOT NULL,
  market_id BYTEA NOT NULL,
  creator_fee_bps_default INT NOT NULL,
  max_total_copied_capital NUMERIC NOT NULL,
  is_open BOOLEAN NOT NULL,
  opened_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE copy_allocations (
  allocation_id BYTEA PRIMARY KEY,
  follower BYTEA NOT NULL,
  strategy_id BYTEA NOT NULL,
  quote_free NUMERIC NOT NULL,
  base_units NUMERIC NOT NULL,
  hwm_equity NUMERIC NOT NULL,
  day_id INT NOT NULL,
  day_realized_pnl NUMERIC NOT NULL,
  max_per_trade NUMERIC NOT NULL,
  max_daily_loss NUMERIC NOT NULL,
  max_slippage_bps INT NOT NULL,
  stop_on_drawdown_bps INT NOT NULL,
  max_open_notional NUMERIC NOT NULL,
  creator_fee_bps INT NOT NULL,
  paused BOOLEAN NOT NULL,
  pending_creator_fees NUMERIC NOT NULL DEFAULT 0
);

CREATE TABLE copy_executions (
  allocation_id BYTEA NOT NULL,
  source_fill_id NUMERIC NOT NULL,
  status TEXT NOT NULL,
  child_fill_id NUMERIC,
  notional NUMERIC,
  reason TEXT,
  tx_hash BYTEA,
  PRIMARY KEY (allocation_id, source_fill_id)
);

CREATE TABLE fee_accruals (
  id BIGSERIAL PRIMARY KEY,
  kind TEXT NOT NULL, -- protocol|creator|referral|maker_rebate
  beneficiary BYTEA NOT NULL,
  token BYTEA NOT NULL,
  amount NUMERIC NOT NULL,
  fill_id NUMERIC,
  block_number BIGINT NOT NULL,
  tx_hash BYTEA NOT NULL,
  log_index INT NOT NULL,
  UNIQUE(tx_hash, log_index, kind, beneficiary)
);

CREATE TABLE referral_edges (
  user_address BYTEA PRIMARY KEY,
  referrer BYTEA NOT NULL,
  bound_at TIMESTAMPTZ NOT NULL,
  bound_tx BYTEA
);

CREATE TABLE equity_snapshots (
  subject_kind TEXT NOT NULL, -- address|allocation|strategy
  subject_id BYTEA NOT NULL,
  ts TIMESTAMPTZ NOT NULL,
  equity NUMERIC NOT NULL,
  flow_adjust NUMERIC NOT NULL DEFAULT 0,
  PRIMARY KEY (subject_kind, subject_id, ts)
);

CREATE TABLE leaderboard_ranks (
  epoch_ts TIMESTAMPTZ NOT NULL,
  period TEXT NOT NULL,
  profile_id UUID NOT NULL,
  rank INT NOT NULL,
  score DOUBLE PRECISION NOT NULL,
  metrics JSONB NOT NULL,
  PRIMARY KEY (epoch_ts, period, profile_id)
);

CREATE TABLE notifications (
  id UUID PRIMARY KEY,
  user_address BYTEA NOT NULL,
  kind TEXT NOT NULL,
  payload JSONB NOT NULL,
  read_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE indexer_cursor (
  pipeline TEXT PRIMARY KEY,
  block_number BIGINT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 18.3 Migration sequencing

1. `001` wallets, markets, vault_ledger, orders, fills, claimables, indexer_cursor  
2. `002` profiles, equity, leaderboard  
3. `003` social  
4. `004` copy_* , inventory_lots  
5. `005` fees, referrals, notifications, proof_audit  

---

## 19. Security Threat Model

### 19.1 STRIDE + DeFi-social extensions

| Threat | Sev | Control |
|--------|-----|---------|
| Vault drain | Crit | Minimal surface; invariants; audit; pause |
| Copy vault drain | Crit | Executor **only** `executeCopy` (not realize/emergencyExit); caps; no arbitrary transfer |
| Fictional fill copy | Crit | fillCommit + FillCalldata hash; age bound; StrategyVault trader |
| Keeper sandwich / selective copy | High | Private relay for public copy; multi-keeper; user pause |
| Leader toxic flow into copies | High | Maker-fill-only default; depth cap; delay; disclose lag |
| MEV sandwich market/IOC | High | Slippage; maxLevels; education |
| Wash / PnL gaming | High | STP; HHI; exclude copy volume; half-life |
| Sybil leaderboards | Med | Min sample; thresholds |
| Thin book MTM manip | High | TWAP winsorize; liquidity badges |
| Social phishing / fake cards | Med | Watermark proof id; tier rules |
| Referral fraud | Med | Once on deposit; no self-ref |
| Upgrade rug | Crit | Timelock; withdraw path |
| Indexer lie / lag | Med | Tiers; degraded mode; RPC optional; solvency reconciler |
| Reorg double copy trigger | High | fillId unique; idempotent executed map; finalized preference for keeper optional |
| SIWE fixation / linkWallet replay | Med | EIP-712 domain; nonce; deadline |
| Admin FEE_ADMIN misconfig | High | Hard caps in code; timelock |
| USDC blacklist/upgrade black swan | High | Monitor; pause market; emergencyExit |
| FeeM-funded gas drain | Med | Do not fund keepers from FeeM plan; per-strategy gas budget |
| Griefing open strategy | High | Cooling period; eligibility; maxTotalCopiedCapital |
| Legal/geo copy classification | High | Geo gate config; disclaimers; legal review before L3 public |
| ERC777 reentrancy | Crit | Token allowlist; guards |
| DoS order spam | Med | Caps; optional cancel fee |
| Secure SDLC | Med | Commit signing; privileged deploy checklist; key ceremony runbook |

### 19.2 Token allowlist

USDC + wS only until listing process.

### 19.3 Audit plan

Internal fuzz → external audit before L1 mainnet TVL raise and **before L3 public copy** → bug bounty.

### 19.4 Incident response

- Pause scopes documented; user FAQ for open orders/claims in limbo  
- Runbooks: pause, indexer rebuild, keeper backlog, solvency divergence, FeeM claim  
- On-call Grafana  

---

## 20. Observability, SLOs & Ops

### 20.1 Stack

OTel + Grafana + Prometheus + structured logs.

### 20.2 Reliability SLOs (gates)

| SLO | Beta | Prod |
|-----|------|------|
| API availability | 99.5% | 99.9% |
| Indexer lag p99 | < 5s | < 2s |
| Vault divergence | 0 material | 0 |
| Wrong green badge rate | measurable via proof_audit_log; target < 0.01% finalized path | same |
| Keeper technical success | — | >99% of non-economic-skips within 30s |

Keeper metric taxonomy: `economic_skip` vs `technical_fail` vs `success`.

### 20.3 Product KPIs (hypotheses — not launch gates)

| KPI | 90d hypothesis |
|-----|----------------|
| Share cards / week | 500 aspirational |
| D7 trader retention | 25% aspirational |
| Copy volume share | 10–30% if L3 live |
| FeeM vs ops gas | not a gate; monitor |

### 20.4 Alerts

P1: vault divergence, pause, keeper down, 5xx burn.  
P2: lag, leaderboard age, badge error spikes.  
P3: copy skip rate, gas spikes.

### 20.5 Playbooks (MUST exist before mainnet)

- Keeper backlog / max fill age skip  
- Indexer rebuild + customer comms (“metrics delayed”)  
- Pause user FAQ (cancel/claim/withdraw)  
- Postgres backup restore (RPO 5m / RTO 1h targets)  
- NATS replay after downtime  

---

## 21. Alternatives Considered

### 21.1 Hybrid CLOB

Rejected for core thesis (operator trust).

### 21.2 AMM-only

Rejected as primary venue.

### 21.3 Option A fully on-chain copy

Rejected for gas/follower scale.

### 21.4 Option B keeper (chosen for L3)

Non-custodial trigger; liveness trust mitigated by multi-keeper + skip policy.

### 21.5 Option C user-pull copy

Followers run bots or sign each mirror. **Pros:** no protocol keeper. **Cons:** worse UX, lower conversion. Keep as escape hatch if keeper regulation fails.

### 21.6 Integrate third-party on-chain CLOB (e.g. Clober) + build social/copy only

| Pros | Cons |
|------|------|
| Fastest path to test “verification via settlement” | Dependency on external venue upgrades/fees/pause |
| Avoid clean-room LOBSTER schedule (est. **2–3×** contract time vs integrate) | FeeM surface may split with venue; less control of events/fill attestation |
| Less audit surface for matching | Differentiation weaker; composability coupling |

**Decision: clean-room L1** for control of FillRegistry, vault integration, FeeM attribution, and copy hooks—but **gas spike PR must kill-switch** to integrate path if LOBSTER gas fails on Sonic. Revisit after spike.

### 21.7 Intent/batch auction for copy windows

Deferred; could reduce MEV for copy cohort later.

### 21.8 Modular monolith vs microservices

Monolith chosen.

### 21.9 Geometric ticks

1.001 MVP.

### 21.10 Flutter only for L1 web surface

Frozen; Next.js L4 optional.

---

## 22. Rollout Plan & Success Metrics

### 22.0 Launch Package first (Rev 5)

Ship **LP-1.0** (§33) to testnet as soon as S0–S10 complete; enable L2–L4 via flags (§34, §37.5). Do not wait for copy/social to “start operations.”

### 22.1 Phases aligned to tiers

| Phase | Tier | Calendar (small team 3–5 eng, rough) |
|-------|------|--------------------------------------|
| 0 | L0 | 1–2 weeks |
| 1 | L1 CLOB+vault+indexer+Flutter trade | 10–16 weeks + audit gate |
| 2 | L2 social | 3–5 weeks |
| 3 | L3 copy beta allowlist | 6–10 weeks + audit |
| 4 | L4 growth | ongoing |
| 5–6 | multi-market / perps | separate designs |

### 22.2 L1 Thin MVP checklist (launch)

**Include:** WC; deposit/withdraw; S/USDC; limit+IOC/market+cancel+claim; TVL caps+pause; protocol fees; profiles; finalized verified PnL; leaderboard; Flutter trade/portfolio/leaderboard; headless e2e; solvency reconciler; FeeM register.

**Exclude from L1:** copy, social posts (optional follow-only MAY slip), referrals, Next.js, points, creator FIFO, multi-market.

### 22.3 Feature flags

`ff_trading`, `ff_market_susdc`, `ff_social`, `ff_copy`, `ff_referrals`, `ff_points` (off until L4).

### 22.4 Staged rollout

Testnet → closed mainnet beta (TVL cap) → public L1 trading → L2 → L3 allowlist copy → public copy.

**Rollback:** pause matching/copy; flags off; free withdraw remains if safe.

### 22.5 Success

Reliability SLOs are gates. Growth KPIs are hypotheses (§20.3).

---

## 23. Risks & Mitigations

| Risk | Sev | Mitigation |
|------|-----|------------|
| CLOB gas UX fail | High | Spike PR; coarsen ticks; integrate venue fallback |
| Thin liquidity | High | Caps; MM incentives L4; honest UX |
| Copy regulatory | High | Geo gates; legal before L3 public |
| Keeper outage | Med | Skip stale; multi-keeper; messaging |
| Reputation gaming | High | §12.3 |
| FeeM policy change | Med | Opportunistic only |
| Contract bug | Crit | Audits; TVL caps early; bounties |
| Scope creep perps | High | Non-goals |
| Leader toxic copy | High | §11.9 |
| **Per-follower copy at viral scale** | **Crit** | **Mode A StrategyPool O(1); Mode B hard-capped (§11.0, §31)** |
| **State growth from idle users** | High | Sparse maps; 0 storage until deposit; prune fills/orders |
| **Open-order griefing / expensive book** | High | Global 50k cap; min notional; per-user 32; optional cancel fee |
| **Redeem bank run on pool** | High | Slippage caps; redeem queue; TVL/liquidity UX |
| **Indexer cost at billion users** | High | Social off-chain; chain indexer only money events; partition by market |

Progressive TVL caps from **first vault deploy** (not only pre-public).

---

## 24. Key Decisions

| # | Decision | Rationale |
|---|----------|-----------|
| KD1 | Full on-chain spot CLOB as truth | Differentiation vs OAuth social |
| KD2 | Spot only V1 | Avoid perps complexity |
| KD3 | Sonic + FeeM opportunistic | Performance + upside; not keeper funding plan |
| KD4 | Clean-room LOBSTER-inspired; integrate fallback if gas spike fails | Control vs schedule risk |
| KD5 | Manual maker claim | Gas |
| KD6 | AssetVault free/reserved/**claimable** (see KD37) | Custody clarity + lazy claim |
| KD7 | wS on book | ERC-20 uniformity |
| KD8 | Copy Option B keeper | Scale |
| KD9 | Hard on-chain risk + maxOpenNotional | Safety |
| KD10 | Creator fee 10% realized profit; **per-lot FIFO**; bps frozen at allocate | Fairness + anti bait-switch |
| KD11 | Risk-adjusted leaderboard; no \(B_f\) until L4 | Anti-collusion |
| KD12 | On-chain money / off-chain social | Practicality |
| KD13 | Go modular monolith | Velocity |
| KD14 | Flutter L1 client; Next.js deferred L4 | Thin MVP |
| KD15 | WalletConnect first | Trust |
| KD16 | Few FeeM-registered proxies | Attribution |
| KD17 | Token allowlist | Safety |
| KD18 | Timelock upgrades; free withdraw default on pause | Admin risk |
| KD19 | Idempotent copy per sourceFillId + **on-chain fill attestation** | Truth |
| KD20 | Monorepo layout | Cohesion |
| KD21 | **Thin L1 MVP without copy/social posts/referrals** | Validate CLOB before copy risk |
| KD22 | **V1 copy child orders = IOC/market only** | Avoid capital deadlock; accept MEV with mitigations |
| KD23 | **StrategyVault-scoped \(E_t\)** for copy strategies | Correct proportional reference |
| KD24 | **One market per strategy** until L5 | MVP consistency |
| KD25 | **Referrer bind once on first deposit** | Clear economics |
| KD26 | **Verification tiers; green only finalized+** | No lying badges |
| KD27 | **Self-trade prevention same trader on match** | Anti-wash |
| KD28 | **TVL caps + pause in vault from day one** | Launch safety |
| KD29 | **Points Phase L4 only** | Sybil |
| KD30 | **copyMakerFillsOnly default true** for public copy beta | Toxic flow |
| KD31 | **Private keeper relay required for public L3** | Copy MEV |
| KD32 | **Canonical USDC address confirmed at deploy; market immutable pair** | Market identity |
| KD33 | **Geo/compliance gate config before L3 public** | Legal |
| KD34 | **Audit + TVL schedule: external audit before mainnet TVL raise and before public copy** | Safety |
| KD35 | **MAX_COPY_AGE 60s; older fills skipped** | Backlog safety |
| KD36 | **Tree index reuse only after fully claimed/canceled zero claimable** | Solvency of queue |
| KD37 | **Three-bucket AssetVault: free / reserved / claimable**; maker proceeds → claimable on settleFill; claim → free | Lazy claim consistent with LOBSTER + solvency |
| KD38 | **StrategyVault first-class L3**; sole \(E_t\) via `equityQuote()`; **no** NavOracle/MarkPoster for safety checks | Single equity path |
| KD39 | **CTV capital via AssetVault pooled free[CTV]** + strict Σ allocation ledger invariant | Closed custody path |
| KD40 | **Creator fees immediate FeeRouter accrue**; never in `quoteFree` / withdrawAvailable | No skim/strand |
| KD41 | **`realize` / `emergencyExit` follower-only**; executor only executeCopy | Non-custodial keeper |
| KD42 | **Fill commitments L3-enabled** (1–2 slots); L1 event-only; prune after FILL_RETENTION; executeCopy re-supplies FillCalldata | Gas + attestation |
| KD43 | **Sell copy: unitAmount ≤ baseUnits or economic skip INSUFFICIENT_BASE** (partial OK) | Long-only spot honesty |
| KD44 | **Gas go/no-go after match path** (post-09a spike criteria), not place/cancel alone | Real UX gas |
| KD45 | **Multi-level IOC: aggregate accounting; CopyExecuted once + per-fill secondary events** | Indexer fidelity |
| KD46 | **Cost scales with active market structure, not registered users** | Billion-user viability |
| KD47 | **Default copy = StrategyPool Mode A (O(1)); Mode B custom ≤256 hard-capped** | Viral scale without gas bomb |
| KD48 | **Copyable leader flow trades as pool vault; leader skin via min share ownership** | One book path, aligned skin |
| KD49 | **No unbounded protocol gas sponsorship for Mode B** | Economic safety |
| KD50 | **Sparse vault storage: no slots for zero balances; no profile-required storage** | State rent avoidance |
| KD51 | **Global open-order hard cap is a product feature, not a temporary limit** | Bounded book expense |
| KD52 | **Social graph / follows / feed never on CLOB chain path** | Off-chain horizontal scale |
| KD53 | **Batch deposit/withdraw routers optional; core vault stays simple** | UX without core complexity |
| KD54 | **At extreme book demand: hybrid settle path is scale-out option, not L1 default** | Preserve full on-chain match until proven need |
| KD55 | **User gas: trader pays own place/cancel; pool depositors pay deposit/redeem only** | Fair cost attribution |
| KD56 | **Extension points + flags + stub routes/modules ship in LP-1.0** | No rewrite for L2–L5 |
| KD57 | **Launch Package LP-1.0 is the deploy unit** (vault+CLOB+fees+profiles+indexer+API+Flutter+ops) | Immediate operations |
| KD58 | **Versioned public API `/v1` frozen; additive only** | Client stability |
| KD59 | **UUPS proxies + timelock for upgradeable surfaces; immutable cores where safer** | Ops + safety |
| KD60 | **IMatchHook / IDepositHook / IFeeHook registered day one (no-op)** | Protocol extensibility |
| KD61 | **addresses.json + OpenAPI + flags are deploy artifacts** | Reproducible ops |
| KD62 | **Testnet public → mainnet beta under TVL cap within same codebase** | Fast path to production |
| KD63 | **Suggested-tx prepare/track is the only server-assisted trading path** | Non-custodial + paymaster-ready |
| KD64 | **Admin pause/TVL/flags operable without redeploy** | Live ops |

---

## 25. Open Questions

Research / non-blocking:

1. Geometric 1.001 vs finer ticks after gas spike numbers.
2. Private mempool ecosystem maturity on Sonic beyond keeper relay.
3. Formal verification scope (vault settleFill?).
4. External keeper incentives marketplace.
5. Profile handle NFT vs registry-only (registry-only L1).
6. Maker rebate magnitude when L4 MM program starts.
7. Whether to allow `copyMakerFillsOnly=false` for opt-in strategies later.
8. Exact audit firm selection (process locked in KD34; vendor open).
9. **StrategyPool redeem queue economics** (auction vs pro-rata vs delayed NAV).
10. **Whether Mode B ships at all in first public L3** or L3 = Mode A only (recommended: **Mode A only** for first public copy).
11. **App-layer gas sponsorship** for first deposit (paymaster) vs user-paid only.
12. **Multi-market StrategyPool NAV** rules when L5 multi-market lands.

---

## 26. References

- Sonic docs: https://docs.soniclabs.com/
- FeeM: https://docs.soniclabs.com/funding/fee-monetization
- Clober LOBSTER: https://docs.clober.io/concepts/introduction
- Ethresearch LOBSTER: https://ethresear.ch/t/enabling-on-chain-order-matching-for-order-book-dexs-revisited-segmented-segment-trees-and-octopus-heaps-explained/15180
- Monad LOBSTER explainer: https://monad.xyz/blog/understanding-lobster
- Invo (positioning contrast): App Store Involio listing

---

## 27. PR Plan

Rough weeks assume 3–5 engineers; contracts critical path noted. **Optional / non-blocking for L1 beta** marked.

### Critical path swimlane (contracts)

PR-01 → 02 → 03 → 03b → 04 → 05 → 06 → 07 → 08 → 09a → **08c gas match spike** → 10 → 09b → 11 → 12 → (L1 audit) → … L3: **13a StrategyVault** → 13b CTV allocations → 14a executeCopy → 14b FIFO fees → 15

### Parallel swimlane (backend/app)

PR-01 → 16 → 17 → 18 → 18b → 19 → 20 → 22 → 25 → 26 → 27 → 31a → 32 → 33  
Social 21/24 and copy 23 after L3 contracts; Next 29 optional.

---

### PR-01 — Monorepo skeleton & tooling
- **Files:** README, Makefile, compose, CI, dirs  
- **Deps:** none | **~3d**  
- Init monorepo.

### PR-02 — Foundry + access control base
- **Deps:** 01 | **~3d**  
- OZ, roles, pause helpers.

### PR-03 — AssetVault three-bucket + deposit/withdraw + reserve
- **Deps:** 02 | **~1–1.5w**  
- **free / reserved / claimable**; reserve/release; claimToFree; solvency **includes claimable**; Settled event deltas.

### PR-03b — TVL caps + pause scopes
- **Deps:** 03 | **~2d**  
- setTvlCap; pause deposits/withdraw/claimToFree scopes; tests.

### PR-04 — MarketRegistry + Factory
- **Deps:** 03b | **~3d**

### PR-05 — PriceBook ticks
- **Deps:** 04 | **~3d**

### PR-06 — Segment tree library
- **Deps:** 02 | **~1–2w**

### PR-07 — Price heap library
- **Deps:** 05 | **~1w**

### PR-08 — OrderBook place/cancel
- **Deps:** 03,06,07 | **~1w**  
- Resting limits; vault reserve.

### PR-08b — Gas spike place/cancel (early signal)
- **Deps:** 08 | **~3–5d**  
- Early place/cancel numbers only; **not** final go/no-go.

### PR-09a — Matching + claim without fees (three-bucket settleFill)
- **Deps:** 08, 03 | **~1–2w**  
- Lazy claim: settleFill → maker claimable; claim → free; STP; multi-level placeIoc return shape; Appendix C races. Optional fillCommit flag off.

### PR-08c — Gas go/no-go after match (kill-switch)
- **Deps:** 09a | **~3–5d**  
- Measure place, cancel, match-1, match-5, claim, settleFill. **Checklist:** p95 gas vs stretch, failed tx rate, state growth/open orders. Fail → integrate third-party CLOB path (§21.6) or coarsen ticks/maxLevels.

### PR-10 — FeeRouter + ReferralRegistry
- **Deps:** 02 | **~1w**  
- onFill; claims; caps; rebate hook with 0 bps.

### PR-09b — Wire fees into match + settleFill
- **Deps:** 09a, 10 | **~3d**

### PR-11 — Testnet deploy scripts S/USDC
- **Deps:** 09b, 04 | **~3d**

### PR-12 — TraderProfileRegistry + EIP-712 linkWallet
- **Deps:** 02 | **~3d**

### PR-13a — StrategyVault isolate + equityQuote + OrderBook trader
- **Deps:** 03b, 09b, 12 | **~1w**  
- Clone/factory; deposit to AssetVault; place/cancel/claim as vault; lastTradePrice mark; no NavOracle.

### PR-13a2 — StrategyPool (Mode A) ERC-4626-like + HWM performance fee (**default L3 path**)
- **Deps:** 13a, 10 | **~1–2w**  
- deposit/mint/redeem; poolVault trades; leader min skin bps; O(1) in depositor count; redeem slippage + queue stub; invariants `invariant_poolShareSolvency`.

### PR-13b — CopyTradingVault Mode B allocate/withdraw + hard cap 64/256 (**optional / post Mode A**)
- **Deps:** 13a2 public beta proven | **~1w**  
- allocate → free[CTV]; Σ allocation ledger; cooling; risk storage; withdrawAvailable; **maxAllocations**.

### PR-14a — Mode B executeCopyNet + fillCommit + IOC shards ≤64 (**only if Mode B ships**)
- **Deps:** 13b, fillCommit enable | **~1w**  
- Net one IOC; pro-rata ≤64; multi-level aggregate; gas budget skip.

### PR-14b — Mode B FIFO lots + immediate creator fee **or** Mode A epoch HWM fee finalize
- **Deps:** 13a2 (Mode A fees) / 14a (Mode B) | **~1–2w**  
- Prefer Mode A HWM fee first.

### PR-15 — FeeM register scripts + runbook
- **Deps:** 11 | **~2d** | re-verify addresses

### PR-16 — Go API skeleton
- **Deps:** 01 | **~3d** | parallel early

### PR-17 — Migrations chain-first schema
- **Deps:** 16 | **~3d** | §18.2 core

### PR-18 — Indexer CLOB/vault
- **Deps:** 17, 11 ABIs | **~1–2w**  
- finalized flag; solvency reconciler.

### PR-18b — Indexer property/reorg tests
- **Deps:** 18 | **~3d**  
- Reorg chaos; rebuild dry-run.

### PR-19 — Market/book APIs + Valkey
- **Deps:** 18 | **~1w**

### PR-20 — SIWE + portfolio + system/status
- **Deps:** 18 | **~1w**  
- SIWE threat tests; degraded mode.

### PR-21 — Social follow/posts/proofs (L2, non-blocking L1)
- **Deps:** 20, 12 | **~1w**

### PR-22 — Leaderboard worker/API
- **Deps:** 18, 20 (profiles from chain events; **not** blocked on PR-21) | **~1w**

### PR-23 — Copy keeper (Mode A minimal: redeem queue + optional; Mode B netting if enabled)
- **Deps:** 13a2, 18 | **~1w**  
- Mode A: no per-fill fanout. Mode B: executeCopyNet shards only.

### PR-23b — Scale load tests
- **Deps:** 23 | **~3–5d**  
- **Mode A:** 100k simulated depositors off-chain accounting check + 1k on-chain deposits; leader trade gas **independent of F**.  
- **Mode B (if any):** 256 alloc burst; gas budget; dead-letter.  
- **Book:** open-order cap pressure; place/cancel storm under 50k cap.

### PR-24 — Notifier (optional L1)
- **Deps:** 21 | **~3d**

### PR-25 — OpenAPI + dart_sdk
- **Deps:** 19–20 | **~3d**

### PR-26 — Flutter shell + WC
- **Deps:** 25 | **~1w**

### PR-27 — Flutter trade + portfolio
- **Deps:** 26, 19, 20 | **~1–2w**

### PR-28 — Flutter social/leaderboard/copy UX
- **Deps:** 26, 22, 21, 23 | **~1–2w** | copy UI behind flag

### PR-29 — Next.js SEO (optional L4)
- **Deps:** 22 | non-blocking

### PR-30 — K8s + Grafana + runbooks
- **Deps:** 16–20 | **~1w**

### PR-31a — Headless e2e deposit-trade-claim-leaderboard
- **Deps:** 11, 18, 19, 22 | **~1w** | **gates L1 beta** before Flutter polish optional

### PR-31b — Mobile e2e (optional after 27)
- **Deps:** 27, 31a | **~3d**

### PR-31c — Copy e2e (L3)
- **Deps:** 23, 14b | **~3d**

### PR-32 — Audit fixes + TVL schedule + invariant suite milestone
- **Deps:** external audit, 31a | **~varies**  
- Progressive caps already in 03b; raise schedule here.

### PR-33 — Public L1 flags
- **Deps:** 32, 27 (or 31a-only beta) | launch L1

### PR-34 — Public L3 copy flags
- **Deps:** 14b audit, 23b, 31c, geo gate | copy public

---

### PR dependency graph (revised)

```mermaid
flowchart TD
  P01[01 skeleton] --> P02[02 contracts base]
  P01 --> P16[16 API]
  P02 --> P03[03 Vault]
  P03 --> P03b[03b TVL/pause]
  P02 --> P06[06 SegTree]
  P02 --> P10[10 Fees]
  P02 --> P12[12 Profile]
  P03b --> P04[04 Registry]
  P04 --> P05[05 PriceBook]
  P05 --> P07[07 Heap]
  P03 --> P08[08 Book rest]
  P06 --> P08
  P07 --> P08
  P08 --> P08b[08b Gas spike]
  P08 --> P09a[09a Match/claim]
  P09a --> P09b[09b Wire fees]
  P10 --> P09b
  P09b --> P11[11 Deploy]
  P09a --> P08c[08c match gas go/no-go]
  P03b --> P13a[13a StrategyVault]
  P09b --> P13a
  P12 --> P13a
  P13a --> P13b[13b CTV allocate]
  P13b --> P14a[14a executeCopy]
  P14a --> P14b[14b FIFO fees]
  P10 --> P14b
  P11 --> P15[15 FeeM]
  P16 --> P17[17 migrations]
  P17 --> P18[18 indexer]
  P11 --> P18
  P18 --> P18b[18b reorg tests]
  P18 --> P19[19 markets API]
  P18 --> P20[20 SIWE/portfolio]
  P18 --> P22[22 leaderboard]
  P20 --> P21[21 social]
  P14a --> P23[23 keeper]
  P18 --> P23
  P23 --> P23b[23b load]
  P19 --> P25[25 OpenAPI]
  P25 --> P26[26 Flutter]
  P26 --> P27[27 trade UI]
  P11 --> P31a[31a headless e2e]
  P18 --> P31a
  P22 --> P31a
  P31a --> P32[32 audit/TVL]
  P32 --> P33[33 public L1]
  P14b --> P34[34 public L3]
  P23b --> P34
```

---

## 28. Appendix A — Numerical Scenarios

### Scenario 1: Limit partial fill + cancel + claim (vault bucket deltas)

Assumptions: price 1 S = 0.50 USDC; Alice **bids** (buy) 100 S → reserves **50 USDC** quote. Bob **sells** 40 S into Alice.

| Step | Alice free Q | Alice reserved Q | Alice claimable base | Alice free base | Bob free base | Bob reserved base | Bob claimable Q | Bob free Q |
|------|--------------|------------------|----------------------|-----------------|---------------|-------------------|-----------------|------------|
| After Alice placeLimit | −50 (from free) | +50 | 0 | 0 | — | — | — | — |
| After match 40 S | 0Δ | −20 | **+40 S claimable** | 0 | −40 reserved/free | −40 | **+20 USDC claimable** | 0 |
| Alice cancel remainder 60 S | +30 free | −30 | 40 S still claimable | 0 | — | — | — | — |
| Alice claim | 0Δ Q | 0 | −40 S | **+40 free S** | — | — | — | — |
| Bob claim | — | — | — | — | — | — | −20 | **+20 free Q** |

Notes: Taker (Bob) settlement is eager on base down / quote to **claimable** if Bob was maker… In this row Bob is **taker selling**: Bob’s base leaves reserved/free **eagerly**; Bob receives quote **eagerly to free** (taker path). Re-label carefully in tests:

**Corrected taker-sell / maker-bid narrative (NORMATIVE):**

- Alice maker bid: reserved quote −20; **claimable base +40 S**.
- Bob taker sell: base −40 from reserved/free; **free quote +20** (minus taker fee from quote).
- Alice later `claim` → claimable base → free base.
- Solvency: ERC20 ≥ Σ free+reserved+claimable+fees at every step (`test_scenario1_bucketDeltas`).

### Scenario 2: Copy profit fee (immediate FeeRouter)

- Follower: 10,000 USDC `quoteFree`; creatorFeeBps=1000.
- Copy buy 1,000 USDC → +2000 S lot cost 1000 + 0.5 fee.
- Follower `realize` sells 500 S for 300 USDC; cost 250; fee attrib 0.125; profit 49.875.
- creatorFee = floor(49.875e6 * 1000/10000).
- **FeeRouter** +creatorFee USDC same tx; follower `quoteFree` += (300 − creatorFee) net of any sell fees; **never** held as pendingCreatorFees.
- `withdrawAvailable` cannot include creatorFee (`test_withdraw_cannot_take_creatorFees`).

### Scenario 3: Deposit-adjusted equity (Dietz)

- E0=1000 → 1100 (+100 PnL). Deposit +500 flow_adjust; equity 1600 not a return. Next to 1500 → modified Dietz on weighted capital.

### Scenario 4: Sell copy insufficient base

- Alloc baseUnits=0; leader sells; keeper `executeCopy` → skip `INSUFFICIENT_BASE`; no state change; batch continues.
- Alloc baseUnits=100; desired 250 → copy sell 100 (partial); fidelity intended 250 vs exec 100.

---

## 29. Appendix B — Gas & State Budget

| Op | Stretch target | Notes |
|----|----------------|-------|
| placeLimit | ≤150k | tree + reserve |
| cancel | ≤120k | tree + release |
| match 1 level **L1 (no fillCommit)** | ≤200k + settleFill | claimable credit O(1) |
| match 1 level **L3 fillCommit on** | ≤210–220k | +1–2 SSTORE commitment |
| match 5 levels | ≤500k L1 budget | maxLevels=5 |
| claim / claimToFree | ≤80k | |
| executeCopy (incl. multi-level child) | ≤350–450k | aggregate |
| realize ≤32 lots | ≤400k | |

**Fill state:** commitments ~1–2 slots each; prune after FILL_RETENTION (~2h). Unbounded full Fill structs **forbidden**.

**Go/no-go checklist (PR-08c):** p95 place/cancel/match1/match5/claim; revert rate under load; open-order storage growth; compare to integrate-Clober alternative if match gas breaks UX.

**MM priority fees:** sub-second blocks → bot-driven cancel/replace; document for retail.

---

## 30. Appendix C — Concurrency & Fund-Safety Matrix

| Scenario | Expected behavior | Test name |
|----------|-------------------|-----------|
| Withdraw with open orders | free-only; reserved locked | `test_withdraw_freeOnly` |
| Withdraw with claimable only | must claimToFree first (or withdraw still free-only; claimable blocked) | `test_withdraw_ignoresClaimable` |
| Claim then withdraw | claimable→free then withdraw | `test_claim_then_withdraw` |
| Pause matching; unclaimed proceeds | claimToFree remains on unless crisis; free withdraw remains | `test_pause_claimable_path` |
| Cancel vs match | conservation of buckets | `invariant_cancelMatch_conservation` |
| Partial fill then cancel | remaining reserved→free; filled maker claimable | `test_partialCancel_claim` |
| Claim twice | second no-ops/reverts 0 | `test_claim_idempotent` |
| settleFill maker credit | maker **claimable** not free | `test_settleFill_lazyMaker` |
| Taker eager credit | taker free updated same tx | `test_settleFill_eagerTaker` |
| Keeper realize | **reverts** not follower | `test_realize_onlyFollower` |
| Keeper emergencyExit | reverts | `test_emergencyExit_onlyFollower` |
| executeCopy only executor | non-executor reverts | `test_executeCopy_onlyExecutor` |
| Stale/pruned fill | revert/skip FILL_EXPIRED | `test_copy_staleFill` |
| Duplicate executeCopy | idempotent | `test_copy_idempotent` |
| Sell no base | INSUFFICIENT_BASE skip | `test_copy_insufficientBase` |
| withdrawAvailable vs creator fee | cannot take fee | `test_withdraw_cannot_take_creatorFees` |
| CTV pooled solvency | Σ alloc = vault CTV buckets | `invariant_ctvAllocationSolvency` |
| StrategyVault equity | free+reserved+claimable+base*mark | `test_strategyVault_equityQuote` |
| TVL cap | deposit reverts | `test_tvlCap` |
| Global open order cap | place reverts | `test_globalOpenOrderCap` |
| Self-trade | skip own maker | `test_stp_sameTrader` |
| Multi-level IOC aggregate | one CopyExecuted totals | `test_copy_multilevel_aggregate` |

**CopyExecuted:** once per sourceFillId with totals; secondary `CopyExecutedFill` per child fill. **Mode A:** no per-user CopyExecuted; pool emits standard OrderMatched + Deposit/Withdraw/Fee.

**Claim abandonment:** unclaimed stays in **claimable** (counts in solvency); user must claim to free then withdraw. Optional auto-claim later with user opt-in.

---

## 31. Scale Architecture & Cost Bounds (Global / Billion Users)

### 31.1 The impossibility result (be explicit)

Assume Sonic can sustain on the order of **~10³ TPS** under stress (historical public peaks cited around ~1.5k TPS; treat as **order-of-magnitude**, re-measure continuously). Even at an optimistic **10,000** CLOB-relevant ops/sec:

| If each of… | Does 1 on-chain op / day | Ops/sec needed |
|-------------|--------------------------|----------------|
| 1M active book users | 1 place or cancel | ~12 |
| 10M | 1 | ~116 |
| 100M | 1 | ~1,160 |
| 1B | 1 | ~11,600 |

That table is only **one op per user per day**. Real retail + bots do far more. A full on-chain CLOB **cannot** give every human a CEX-like open order habit at internet population scale.

**Conclusion (NORMATIVE product truth):**

> **Billions of users** means billions of *accounts / social graphs / pool depositors*.  
> It does **not** mean billions of *resting orders* or *per-follower child trades*.

Any design that couples follower count to match gas or SSTOREs will become expensive and eventually unusable. Rev 4 forbids that coupling for the default path.

### 31.2 Participation tiers (NORMATIVE)

```text
┌─────────────────────────────────────────────────────────────┐
│ T0 Spectator — follow, feed, leaderboard, share cards         │
│ Cost: off-chain only (API/DB). On-chain: 0                    │
├─────────────────────────────────────────────────────────────┤
│ T1 Pool investor — StrategyPool deposit/redeem (Mode A)       │
│ Cost: O(1) per deposit/redeem. Trades: O(1)/leader fill       │
├─────────────────────────────────────────────────────────────┤
│ T2 Active trader — AssetVault + OrderBook                     │
│ Cost: user-paid gas per place/cancel/claim; sparse balances   │
├─────────────────────────────────────────────────────────────┤
│ T3 Custom copy — Mode B allocations (hard-capped slots)       │
│ Cost: O(batch) per leader fill; slots ≤ 256/strategy          │
├─────────────────────────────────────────────────────────────┤
│ T4 Market maker — multiple keys, tight cancel/replace         │
│ Cost: high self-paid gas; tooling; optional rebate L4         │
└─────────────────────────────────────────────────────────────┘
```

**Funnel expectation (product, not chain law):**  
T0 ≫ T1 ≫ T2 ≫ T3 ≈ T4. Viral loops live in T0→T1. The CLOB’s job is deep, honest price discovery among T2/T4 with **bounded** open state.

### 31.3 What makes the *order book* stay cheap

| Control | Mechanism | Expense prevented |
|---------|-----------|-------------------|
| **Global open-order cap** | 50k hard / market | Unbounded tree/state growth |
| **Per-user open cap** | 32 / market | Single-key spam |
| **Min notional + lot** | 1 USDC / 0.01 S | Dust griefing |
| **Lazy maker claim** | claimable bucket | Match gas independent of maker claim storms in-loop |
| **maxLevels** | 5 | Pathological deep takes |
| **Sparse vault maps** | no write if zero | Billions of never-depositors = 0 slots |
| **No fill body storage L1** | events only | Match state bloat |
| **fillCommit prune** | 2h retention when L3 | Temporary only |
| **Tree index reuse** | after zero claimable | Slot recycling |
| **Optional order TTL** | permissionless expire | Abandoned rests |
| **Optional cancel fee** | config | Cancel/replace grief |
| **STP** | same trader | Wash inventory churn |

**Important:** The open-order cap means under extreme demand, **place reverts** when full. That is intentional. UX: “Book full — cancel/expire or use market IOC.” Prefer this over unbounded expense.

### 31.4 What makes *copy* stay cheap

| Path | Cost model | Scales to |
|------|------------|-----------|
| **Mode A StrategyPool** | Leader trades once; NAV updates for all | **Billions of depositors** |
| Mode B netted batch | One IOC + ≤256 SSTORE updates | Whales / power users only |
| Mode B N separate IOCs | **Forbidden** | — |
| Fully on-chain fanout | **Forbidden** | — |

**Mode A creator fees** crystallize at pool HWM (redeem/epoch)—**one fee path**, not F FIFO walks.

### 31.5 Backend scale (billions of social users)

| Component | Scale strategy |
|-----------|----------------|
| Follow graph / feed | PostgreSQL (later shard by user id); **never** on-chain |
| Sessions / SIWE | Valkey; TTL |
| Indexer | Only **chain money events**; partition by `market_id` / block |
| Leaderboard | Incremental updates from fills; not full recompute of all users |
| Notifications | Queue; droppable; no chain |
| API book | Valkey snapshot of top-of-book; WS fanout |
| Proof badges | Finalized tier; don’t re-RPC every card render |

**Anti-pattern:** indexing every wallet that ever connected. Only index addresses that appear in vault/book/pool events.

### 31.6 FeeM and “is gas expensive for the protocol?”

- **Users** pay gas for T2/T4 actions and T1 deposit/redeem.
- **Protocol** pays keeper gas only for Mode B (capped) and redeem queues / optional auto-claim.
- **FeeM** can rebate protocol/app revenue from contract gas—**opportunistic**, not required for solvency of the cost model.
- At high T2 activity, FeeM may improve unit economics; at high T0-only growth, FeeM is irrelevant (correct—social is off-chain).

### 31.7 Optional scale-out: hybrid matching (KD54 — not L1 default)

If PR-08c or mainnet shows on-chain match cannot support required **T2/T4** throughput at acceptable gas:

1. **Keep** AssetVault custody + settlement commitments on Sonic.
2. Move **matching** to a constrained sequencer / batch auction with fraud or validity proofs.
3. **Preserve** Mode A pool and verified PnL from settled fills.

This is an **escape hatch**, not the opening move—full on-chain match remains the L1 differentiator until numbers force otherwise.

### 31.8 Economic UX: who pays what (NORMATIVE)

| Action | Who pays gas | Protocol gas? |
|--------|--------------|---------------|
| Register / follow / post | Off-chain | No |
| First vault deposit | User | Optional limited paymaster for onboarding |
| place/cancel/claim | Trader | No |
| Pool deposit/redeem | Depositor | No |
| Mode B executeCopyNet | Keeper (budget-capped) | Yes, bounded |
| Leader trade in pool | Leader | No |

**Never** amortize Mode B cost by taxing all pool users silently without disclosure.

### 31.9 Capacity planning (order-of-magnitude)

Assume:

- Open orders hard cap **50,000** / market → storage O(50k) order slots + tree nodes (bounded).
- Active makers **100–1,000** bots + retail rests under cap.
- Pool depositors **10M–1B** → storage O(non-zero share balances) only; trade gas **independent of F**.
- Custom Mode B **≤256** / strategy × **S** strategies → hard product limit.

**Chain state growth drivers to monitor (dashboards):**

1. `open_orders_global`
2. `nonzero_vault_balances`
3. `nonzero_pool_share_accounts`
4. `fill_commitments_live` (should stay near 0 after prune)
5. `mode_b_allocations_live`

Alert if (1) or (4) trend toward caps/retention failure; (3) is healthy growth.

### 31.10 Revised L3 launch recommendation

| Step | Ship |
|------|------|
| L3a | **StrategyPool Mode A only** + leader skin + HWM fee |
| L3b | Redeem queue hardening + scale tests (PR-23b) |
| L3c | Mode B custom (optional) only if whale demand proven |

Do **not** launch public copy with Mode B as default.

---

## 32. Appendix D — Cost Model Worked Examples

### D1. 100M spectators, 1M pool depositors, 5k open orders

| Item | On-chain cost |
|------|----------------|
| 100M spectators | **0** |
| 1M pool depositors (each deposited once) | ~1M share balance slots (sparse); **no** cost per day if idle |
| Leader places 100 trades/day | **100** place/match paths — **same if depositors were 10 or 1M** |
| 5k resting orders | Bounded book state |

### D2. Mode B disaster case (forbidden pattern)

| Pattern | 10,000 followers × 100 leader fills/day |
|---------|----------------------------------------|
| 1 IOC + ledger update each | ~1M allocation updates/day → **unsustainable** gas + keeper |
| Rev 4 response | Cap 256; default Mode A |

### D3. Netting vs pool

| F followers | Netted Mode B (1 IOC + F updates) | Mode A pool |
|-------------|-----------------------------------|-------------|
| 10 | Feasible | Feasible |
| 256 | Marginal (one shard) | Feasible |
| 10,000 | **No** | Feasible |
| 1,000,000 | **No** | Feasible |

### D4. Book full behavior

When `openOrders == 50_000`: `placeLimit` reverts `BOOK_FULL`. Users may `placeIoc` (takes liquidity, doesn’t add rest) if taker path allowed under gas. MMs cancel to free slots. **This is cheaper than raising cap without bound.**

### D5. FeeM offset (illustrative only)

If place costs ~150k gas and FeeM returns a large share of base fee to the app, **protocol** revenue may offset **indexer/keeper** opex—not user gas. Users still need S for T2 actions unless a paymaster sponsors.

---

### Rev 4 summary (scale)

1. **Billions of users ≠ billions of book participants.**  
2. **Default copy = StrategyPool (O(1)).**  
3. **Book expense bounded by hard caps + sparse state + lazy claim.**  
4. **Social is off-chain.**  
5. **Hybrid match is emergency scale-out, not the brand promise on day one.**  
6. **Mode B custom copy is a capped premium feature, not the viral path.**

---

## 33. Launch Package LP-1.0 — Deploy Immediately

### 33.1 Definition of “deployable and operable”

LP-1.0 is **done** when a non-core engineer can:

1. `make up` → local stack healthy in ≤15 minutes  
2. Deploy contracts to Sonic testnet via `DeployLP1.s.sol`  
3. Point configs at `addresses.json`  
4. Run indexer + API + leaderboard  
5. Connect Flutter (or curl + WalletConnect) and complete:  
   **deposit → place limit → match (or self-cross with second wallet) → claim → see portfolio + leaderboard**  
6. Pause market / lower TVL cap from admin without redeploy  
7. Observe Grafana dashboards and page on vault divergence  

Mainnet beta is the **same artifacts** with different config + lower TVL caps + audit gate.

### 33.2 LP-1.0 included vs excluded

| Area | IN (live) | OUT (stub/flag only) |
|------|-----------|----------------------|
| AssetVault 3-bucket | ✓ | — |
| OrderBook place/cancel/match/claim S/USDC | ✓ | advanced order types |
| FeeRouter protocol maker/taker | ✓ | creator pool fee live accrual optional stub |
| Profile registry + linkWallet | ✓ | NFT handles |
| Indexer + solvency reconciler | ✓ | — |
| API auth, book, portfolio, traders, leaderboard, system, tx prepare | ✓ | — |
| Flutter trade UX | ✓ | — |
| StrategyPool / CTV | Deploy **paused** or omit proxy init | user-facing copy |
| Social / referrals / points | Routes 501 | — |
| Keeper / notifier | Binary `--disabled` | — |
| Multi-market | Factory supports N; **one** market created | more markets = config |
| FeeM | Register scripts | revenue ops maturity |

### 33.3 Deployment topology (minimum production)

```text
                    ┌──────────── Internet ────────────┐
                    │  Flutter / WC users               │
                    │  Admin (VPN / allowlist)          │
                    └───────────────┬──────────────────┘
                                    │ HTTPS
                    ┌───────────────▼──────────────────┐
                    │  Ingress / TLS                    │
                    │  api (2+ replicas)                │
                    └─┬───────────┬───────────┬────────┘
                      │           │           │
              ┌───────▼──┐  ┌─────▼─────┐  ┌──▼────────┐
              │ Postgres │  │  Valkey   │  │   NATS    │
              └───────▲──┘  └───────────┘  └─────▲─────┘
                      │                          │
              ┌───────┴──────────┐    ┌──────────┴────────┐
              │ indexer (1+ HA)  │    │ leaderboard worker│
              └────────┬─────────┘    └───────────────────┘
                       │ RPC
              ┌────────▼─────────┐
              │ Sonic (testnet/  │
              │ mainnet)         │
              └──────────────────┘
```

Local: all of the above in `docker-compose` + Anvil **or** Sonic testnet RPC.

### 33.4 Contract deploy sequence (single script)

`script/DeployLP1.s.sol` **MUST** deploy and wire in order:

1. `TimelockController` + roles (`DEFAULT_ADMIN`, `PAUSER`, `FEE_ADMIN`, `MARKET_ADMIN`, `HOOK_ADMIN`)  
2. `FeatureGate` (all features default as §16.0)  
3. `AssetVault` (proxy)  
4. `FeeRouter` (proxy)  
5. `MarketRegistry` + `MarketFactory`  
6. Libraries linked `OrderBook` implementation + proxy  
7. `TraderProfileRegistry`  
8. **Optional:** `StrategyPoolFactory` + implementations **uninitialized for public use** / `FEATURE_STRATEGY_POOL=false`  
9. Create market `S/USDC` (wS + canonical USDC), set TVL cap, fees  
10. Grant OrderBook `reserve/release/settleFill` on vault  
11. Write `deployments/<network>/addresses.json` + `.env.example` snippet  

**Idempotent configure:** `ConfigureMarket.s.sol` for fee/TVL/pause without full redeploy.

### 33.5 Seed & market making for day-one ops

Without liquidity the product looks broken. LP-1.0 ops **MUST** include:

| Step | Action |
|------|--------|
| Seed inventory | Ops wallet deposits quote+base under TVL |
| Ladder | Script `scripts/mm_seed_book.ts` or Foundry script places ±N ticks |
| Health | Alert if top-of-book empty > 5m during market hours flag |
| Document | `runbooks/seed-liquidity.md` |

Not a full MM desk—enough for demo and early users.

### 33.6 Security gates before mainnet beta

| Gate | Requirement |
|------|-------------|
| Invariant suite green | Appendix C names |
| External review | At least one audit **or** time-boxed contest for vault+book before raising TVL above small cap |
| TVL cap | Start e.g. **$25k–$100k** quote |
| Multisig | Admin on timelock; no EOA superpower in mainnet |
| Pause drill | Practiced once on testnet |
| Bug bounty | Optional but recommended when public |

### 33.7 Success metrics for “operations started”

Within 7 days of testnet public:

- ≥1 market live continuously  
- Indexer lag p99 within SLO or degraded banner working  
- ≥ N external wallets traded (team-defined, e.g. 50)  
- Zero critical severity custody incidents  
- Flag toggles for social/copy verified without redeploy  

---

## 34. Day-One Extensibility Endpoints

### 34.1 Principles

1. **Additive versioning:** `/v1` only gains fields/routes; no breaking renames.  
2. **Flags before forks:** features die behind `FeatureGate` + API flags.  
3. **Hooks over hardcoding:** match/deposit/fee hooks for protocol evolution.  
4. **Raw event sink:** unknown chain logs stored, not dropped.  
5. **Prepare-tx pattern:** new intents = new `tx/prepare` kinds, not new custody.  
6. **Horizontal workers:** new `cmd/*` binaries subscribe to NATS without changing API binary.  

### 34.2 Contract extension matrix

| Extension | Day-one surface | Enable path |
|-----------|-----------------|-------------|
| New market | `MarketFactory.create` | MARKET_ADMIN |
| Fee schedule | `FeeRouter` + registry caps | FEE_ADMIN + timelock |
| Match analytics / points | `IMatchHook` | HOOK_ADMIN |
| Deposit referral bind | `IDepositHook` | HOOK_ADMIN |
| StrategyPool | Factory deployed; `FEATURE_STRATEGY_POOL` | FeatureGate + init |
| Mode B CTV | Implementation deployed; flag | FeatureGate |
| Fill commitments | `setFillCommitmentsEnabled` | admin |
| Hybrid matcher | New contract + vault settlement adapter interface reserved | separate ADR |
| Paymaster | Off-chain + `tx/prepare` field `sponsorship` | API flag |
| Multi-asset portfolio views | API only | — |
| Perps | **Out of scope**; do not overload spot OrderBook | new system |

**Reserved interface (deploy empty adapter registry):**

```solidity
interface ISettlementAdapter {
    // Future hybrid/offchain-match settle path into AssetVault
    function settleBatch(bytes32 batchId, bytes calldata payload) external;
}
// Registry: settlementAdapters[id] = address(0) initially
```

### 34.3 API extension matrix

| Capability | Route / mechanism | LP-1.0 behavior |
|------------|-------------------|-----------------|
| Feature discovery | `GET /v1/system/flags` | live map |
| Capabilities | `GET /v1/system/capabilities` | lists markets, features, chainId, addresses hash |
| Webhooks | `POST /v1/webhooks` | validate URL; deliver CHAIN events when enabled |
| Extensions | `POST /v1/ext/{name}` | 404/501 if unregistered |
| Social | `/v1/social/*` | 501 `FEATURE_DISABLED` |
| Copy | `/v1/copy/*` | 501 until L3 |
| Referrals | `/v1/referrals/*` | 501 |
| Admin config | `/v1/admin/flags`, `.../markets/{id}/pause`, `.../tvl` | live |
| Pagination cursor | all list endpoints | live standard `?cursor=&limit=` |
| ETag / Cache-Control | book endpoints | live |

### 34.4 Data model extension (JSONB + version)

Money tables stay normalized. Extensibility columns day one:

```sql
-- on relevant tables
metadata JSONB NOT NULL DEFAULT '{}',
schema_version INT NOT NULL DEFAULT 1
```

Events of unknown type → `chain_events_raw(id, tx_hash, log_index, topic0, data, block_number, inserted_at)`.

### 34.5 Client extension

- Feature-flagged routes already in router  
- `capabilities` drives showing Copy/Social tabs  
- Deep link table versioned in app config  

### 34.6 What we deliberately do **not** over-abstract day one

- Generic “plugin WASM runtime”  
- On-chain governance DAO  
- Multi-chain router  
- Full intent language  

Those can attach later via hooks/adapters without blocking LP-1.0.

---

## 35. Complete API Surface (OpenAPI Contract)

**Normative:** `services/api/openapi/openapi.yaml` is the contract. Below is the required route set for LP-1.0 generators (`packages/dart_sdk`).

### 35.1 System & flags

| Method | Path | Auth | LP-1.0 |
|--------|------|------|--------|
| GET | `/healthz` | no | live |
| GET | `/readyz` | no | live (deps) |
| GET | `/v1/system/status` | no | live — chain head, indexer head, degraded, pause |
| GET | `/v1/system/flags` | no | live |
| GET | `/v1/system/capabilities` | no | live |
| GET | `/v1/system/addresses` | no | live — checksummed address book |

### 35.2 Auth

| Method | Path | Auth | Notes |
|--------|------|------|-------|
| GET | `/v1/auth/siwe/nonce` | no | |
| POST | `/v1/auth/siwe/verify` | no | returns session |
| POST | `/v1/auth/logout` | session | |
| GET | `/v1/auth/me` | session | address, linked profile |

### 35.3 Markets & book

| Method | Path | Notes |
|--------|------|-------|
| GET | `/v1/markets` | list; multi-market ready |
| GET | `/v1/markets/{marketId}` | config, fees, pause, TVL |
| GET | `/v1/markets/{marketId}/book` | depth L2 snapshot `bids[]/asks[]` |
| GET | `/v1/markets/{marketId}/trades` | recent fills |
| GET | `/v1/markets/{marketId}/ticker` | last, 24h vol (best-effort) |
| WS | `/v1/ws/markets/{marketId}` | book + trades (or SSE if WS deferred: `GET /v1/sse/...`) |

### 35.4 Portfolio & tx

| Method | Path | Notes |
|--------|------|-------|
| GET | `/v1/portfolio/{address}` | free/reserved/claimable + open orders |
| GET | `/v1/portfolio/{address}/orders` | open/historical |
| GET | `/v1/portfolio/{address}/fills` | |
| POST | `/v1/tx/prepare` | body: intent enum + params |
| POST | `/v1/tx/track` | txHash → status/indexing |
| GET | `/v1/tx/{txHash}` | |

**Prepare intents (enum, extensible):**  
`deposit`, `withdraw`, `place_limit`, `place_ioc`, `cancel`, `cancel_all`, `claim`, `wrap_native`, `unwrap_native`,  
`pool_deposit` (disabled), `pool_redeem` (disabled), `allocate_copy` (disabled).

### 35.5 Traders & leaderboard

| Method | Path | Notes |
|--------|------|-------|
| GET | `/v1/traders/{address}` | profile + metrics + verification tier |
| GET | `/v1/traders/{address}/fills` | |
| GET | `/v1/traders/{address}/equity` | series |
| GET | `/v1/leaderboard` | `?window=24h\|7d\|30d\|all&sort=score` |
| GET | `/v1/leaderboard/proofs/{id}` | share card proof object |

### 35.6 Social / copy / referrals (stub)

| Method | Path | LP-1.0 |
|--------|------|--------|
| GET/POST | `/v1/social/feed` | 501 |
| POST | `/v1/social/posts` | 501 |
| POST | `/v1/social/follow/{address}` | 501 |
| GET | `/v1/copy/strategies` | 501 |
| POST | `/v1/copy/strategies/{id}/deposit` | 501 |
| GET | `/v1/referrals/me` | 501 |

Response body standard:

```json
{ "error": "FEATURE_DISABLED", "feature": "social", "message": "Coming soon" }
```

### 35.7 Admin

| Method | Path | Auth |
|--------|------|------|
| GET/PUT | `/v1/admin/flags` | admin |
| POST | `/v1/admin/markets/{id}/pause` | admin |
| POST | `/v1/admin/markets/{id}/tvl` | admin |
| GET | `/v1/admin/solvency` | admin |
| POST | `/v1/admin/indexer/reindex` | admin (dangerous; confirm token) |

### 35.8 Webhooks & ext

| Method | Path | Notes |
|--------|------|-------|
| POST | `/v1/webhooks` | register HTTPS endpoint + secret |
| GET | `/v1/webhooks` | list own |
| DELETE | `/v1/webhooks/{id}` | |
| POST | `/v1/ext/{extensionName}` | plugin; 404 if missing |

### 35.9 Error model (standard)

```json
{
  "error": "CODE",
  "message": "human",
  "details": {},
  "request_id": "uuid",
  "docs": "https://docs.example/errors/CODE"
}
```

Codes: `FEATURE_DISABLED`, `UNAUTHENTICATED`, `FORBIDDEN`, `NOT_FOUND`, `VALIDATION`, `CHAIN_REORG`, `DEGRADED`, `RATE_LIMITED`, `INTERNAL`.

---

## 36. Operations, Deploy Pipeline & Runbooks

### 36.1 Environments

| Env | Chain | Purpose |
|-----|-------|---------|
| `local` | Anvil or testnet RPC | Dev |
| `testnet` | Sonic testnet | Public dogfood |
| `mainnet-beta` | Sonic mainnet | Capped TVL |
| `mainnet` | Sonic mainnet | Post-audit raise |

Same images; different `configs/*.yaml` + secrets.

### 36.2 CI pipeline (day one)

```text
PR → lint → go test → foundry test → forge coverage gate →
     openapi validate → dart analyze (if app touched) →
     docker build api/indexer/leaderboard
main → push images → (manual) deploy testnet
tag v* → deploy mainnet-beta with approval
```

### 36.3 Makefile targets (required)

```text
make up                 # compose stack
make down
make migrate
make contracts-test
make contracts-deploy-testnet
make addresses-sync     # abis + addresses → packages/
make openapi-gen        # dart_sdk
make e2e-smoke          # deposit-trade-claim headless
make dashboards         # print Grafana URLs
```

### 36.4 Observability (ship with LP-1.0)

**Metrics (OTel → Prometheus/Grafana):**

- `indexer_block_lag`
- `indexer_logs_per_sec`
- `vault_balance_divergence` (critical)
- `api_request_latency_ms`
- `api_5xx_rate`
- `book_open_orders`
- `nats_consumer_lag`
- `rpc_error_rate`

**Alerts:** P1 vault divergence > 0 for 2m; P1 indexer lag > 60s; P2 API 5xx > 1%; P2 empty book.

**Logs:** structured JSON; `request_id`, `address`, `tx_hash`, `market_id`.

### 36.5 Runbooks (files that MUST exist in repo)

| File | Purpose |
|------|---------|
| `docs/runbooks/local-dev.md` | 15-minute setup |
| `docs/runbooks/deploy-testnet.md` | contract + k8s |
| `docs/runbooks/deploy-mainnet-beta.md` | caps, multisig |
| `docs/runbooks/pause-market.md` | incident |
| `docs/runbooks/indexer-rebuild.md` | from checkpoint |
| `docs/runbooks/vault-divergence.md` | P1 |
| `docs/runbooks/seed-liquidity.md` | MM seed |
| `docs/runbooks/key-ceremony.md` | roles, timelock |
| `docs/runbooks/feature-flags.md` | enable social/copy |
| `docs/runbooks/incident-comms.md` | status banner text |

### 36.6 Secrets & keys

| Key | Storage | Use |
|-----|---------|-----|
| Deployer | CI OIDC / cold | rare |
| Timelock proposers | multisig | upgrades |
| PAUSER | hardware / multisig | emergency |
| Indexer RPC | secret mgr | multi-provider list |
| Admin API | mTLS or JWT secret | ops |
| Webhook HMAC | DB encrypted | deliveries |

**Never** put hot private keys for user funds—protocol is non-custodial.

### 36.7 Backup & DR

- Postgres: continuous backup / PITR if available; else nightly + WAL  
- NATS: JetStream file store on PVC  
- Addresses & ABIs: git  
- RTO API: restore DB + redeploy images ≤ 1h  
- RPO: ≤ 5m  

### 36.8 Rate limits & abuse

| Surface | Limit (default) |
|---------|-----------------|
| SIWE nonce | 10/min/IP |
| prepare tx | 60/min/address |
| read book | 120/min/IP (cache) |
| admin | allowlist only |

---

## 37. Implementation Sprint Plan (Fast Path)

Assume **small team (3–5)** focused on LP-1.0. Parallel tracks. Calendar is aggressive but realistic if scope is protected.

### 37.1 Track overview

```text
Week 1–2   Scaffold + vault + registry + CI + compose
Week 2–4   OrderBook place/cancel + match/claim + gas spike
Week 3–5   FeeRouter + profiles + testnet deploy scripts
Week 4–6   Indexer + API (book/portfolio/tx) + leaderboard
Week 5–7   Flutter trade UX + e2e smoke
Week 6–7   Ops: k8s, Grafana, runbooks, seed MM, admin
Week 7–8   Testnet public dogfood + fixes
Week 8+    Audit window ‖ mainnet-beta under TVL cap
```

Copy/social **do not** block testnet public LP-1.0.

### 37.2 Sprint backlog mapped to PRs (compressed)

| Sprint | Deliverables | Exit criteria |
|--------|--------------|---------------|
| S0 | Monorepo, CI, compose, OpenAPI skeleton, FeatureGate, hooks no-op | `make up` green |
| S1 | AssetVault 3-bucket + TVL/pause + invariants | Foundry pass |
| S2 | MarketRegistry/Factory + OrderBook place/cancel | gas snapshot place/cancel |
| S3 | Match + claim + settleFill lazy claim | Appendix C core tests |
| S3b | PR-08c gas go/no-go | decision recorded ADR |
| S4 | FeeRouter + ProfileRegistry + DeployLP1 | testnet addresses.json |
| S5 | Indexer + solvency + migrations | lag < target on testnet |
| S6 | API live routes + tx prepare + flags + stubs 501 | OpenAPI complete |
| S7 | Leaderboard worker + trader metrics | scores move on fills |
| S8 | Flutter WC + trade + portfolio + LB | e2e-smoke |
| S9 | k8s + Grafana + runbooks + admin + seed | ops checklist ✓ |
| S10 | Testnet public | external users trade |
| S11 | Audit fixes + mainnet-beta cap | real volume under cap |

### 37.3 Parallelism

| Contracts | Backend | App | Ops |
|-----------|---------|-----|-----|
| S1–S4 | S0 OpenAPI, S5–S7 | S0 shell, S8 | S0 compose, S9 |

### 37.4 Definition of Ready for mainnet-beta

- [ ] All Appendix F mainnet-beta checks  
- [ ] TVL cap set  
- [ ] Multisig/timelock live  
- [ ] Pause drill done  
- [ ] Public status page or in-app banner path  
- [ ] FeeM registered (optional)  
- [ ] Support channel + incident runbook  

### 37.5 Post-LP-1.0 enablement order (no rewrite)

1. Flip social flags + implement `/v1/social` (L2)  
2. Enable StrategyPool feature + Flutter copy tab (L3a)  
3. Referrals hook on deposit (L4)  
4. Mode B only if needed  
5. Multi-market via factory  
6. Hybrid settlement adapter only if gas forces  

---

## 38. Appendix E — Config, Feature Flags & Addresses Manifest

### 38.1 `addresses.json` schema

```json
{
  "chainId": 146,
  "network": "sonic-mainnet",
  "deployedAt": "ISO-8601",
  "contracts": {
    "FeatureGate": "0x...",
    "Timelock": "0x...",
    "AssetVault": "0x...",
    "FeeRouter": "0x...",
    "MarketRegistry": "0x...",
    "MarketFactory": "0x...",
    "OrderBook_S_USDC": "0x...",
    "TraderProfileRegistry": "0x...",
    "StrategyPoolFactory": "0x...",
    "wS": "0x...",
    "USDC": "0x..."
  },
  "markets": {
    "S_USDC": {
      "marketId": "0x...",
      "base": "wS",
      "quote": "USDC",
      "orderBook": "OrderBook_S_USDC"
    }
  },
  "gitCommit": "sha",
  "featureGateDefaults": {
    "FEATURE_MATCHING": true,
    "FEATURE_STRATEGY_POOL": false
  }
}
```

### 38.2 API config keys (env)

```text
HTTP_ADDR=:8080
DATABASE_URL=postgres://...
VALKEY_URL=redis://...
NATS_URL=nats://...
RPC_URLS=https://rpc1,https://rpc2
CHAIN_ID=146
ADDRESSES_FILE=/config/addresses.json
INDEXER_START_BLOCK=...
INDEXER_FINALITY_DEPTH=10
FEATURE_FLAGS_JSON={"social":false,"copy":false}
ADMIN_AUTH_MODE=mtls
OTEL_EXPORTER_OTLP_ENDPOINT=...
KEEPER_ENABLED=false
NOTIFIER_ENABLED=false
```

### 38.3 Feature flags (API + optional on-chain gate)

| Flag | Default | Effect |
|------|---------|--------|
| `trading` | true | prepare place/cancel |
| `social` | false | 501 vs live |
| `copy` | false | 501 vs live |
| `referrals` | false | 501 vs live |
| `gas_sponsorship` | false | prepare sponsorship field |
| `maintenance_mode` | false | reads OK; prepare disabled |
| `leaderboard_public` | true | |
| `webhooks` | false | |

On-chain `FeatureGate` is source of truth for **settlement-affecting** features; API flags for **UX**.

---

## 39. Appendix F — Go-Live Checklists

### F1. Local

- [ ] `make up` — postgres, nats, valkey, api, indexer, leaderboard healthy  
- [ ] `make migrate`  
- [ ] Anvil/testnet contracts deployed or mocked  
- [ ] `make e2e-smoke` green  
- [ ] Flutter debug connects WC  

### F2. Testnet public

- [ ] `addresses.json` committed  
- [ ] FeatureGate defaults verified on-chain  
- [ ] TVL cap set  
- [ ] Indexer at tip; solvency 0 divergence  
- [ ] Grafana alerts armed  
- [ ] Seed liquidity script run  
- [ ] Pause drill completed  
- [ ] Flutter release / internal testflight pointing at testnet  
- [ ] Status banner path tested (`maintenance_mode`)  
- [ ] Runbooks linked from README  

### F3. Mainnet-beta

- [ ] Audit / contest findings closed or accepted  
- [ ] Multisig + timelock owns admin  
- [ ] Low TVL cap  
- [ ] Canonical USDC + wS verified  
- [ ] FeeM registration attempted/documented  
- [ ] Support contact + incident comms  
- [ ] Backup restore drill  
- [ ] Legal/geo banner if required  
- [ ] Rollback plan: pause matching + disable prepare  

### F4. “Operations started” sign-off

| Role | Sign-off |
|------|----------|
| Eng lead | Checklists F2/F3 |
| Ops | Alerts + runbooks |
| Security | Keys + pause |
| Product | Seed book + UX smoke |

---

### Rev 5 summary (deploy-now)

1. **LP-1.0** is a full operable product: vault + CLOB + fees + profiles + indexer + API + Flutter + ops.  
2. **Extension points from day one:** hooks, FeatureGate, stub routes, factories, prepare-tx intents, raw events, NATS `EXT`, webhook registry.  
3. **Same codebase** promotes testnet → mainnet-beta via config + caps.  
4. **Copy/social/referrals** enable by flags/implementations—**no API or monorepo rewrite**.  
5. **Fast path sprints** protect scope so you can start operating ASAP, then scale features and markets.

---

*End of design document (Rev 5).*
