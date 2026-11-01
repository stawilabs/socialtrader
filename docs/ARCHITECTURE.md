# Architecture

Three layers, one source of truth: settlement is on chain, the service only reads the chain and prepares calldata, and the chat application is the member-facing surface.

## System context

```text
┌──────────────────────────────┐        ┌──────────────────────────────────┐
│ Chat app (stawilabs/chat,    │ Connect│ socialtrader service (Go, Frame) │
│ feat/socialtrader module)    │◄──────►│ apps/default                     │
│ join / leave / leader sheets │        │ indexer · chat link · SIWE links │
└──────────────┬───────────────┘        │ CreatePool (pool-creator key)    │
               │ wallet signs           └────────┬───────────┬─────────────┘
               ▼                                 │ eth_call  │ Postgres
┌──────────────────────────────┐                 │ getLogs   ▼
│ Flutter terminal             │                 │      pools, memberships,
│ apps/socialtrader (web sign) │                 │      events, nav snapshots,
└──────────────┬───────────────┘                 │      fills, wallet links
               │ wallet signs                    │
               ▼                                 ▼
┌───────────────────────────────────────────────────────────────────────────┐
│ Sonic: PoolFactory → StrategyPool ─(as trader)─► OrderBook ─► AssetVault   │
│        FeeRouter · MarketFactory · MarketRegistry · FeatureGate · Timelock │
└───────────────────────────────────────────────────────────────────────────┘
```

Chat ⇄ service: the chat service publishes a durable `chat.room.event.published` fact for bound rooms (member added or removed); the service posts pool cards back as a service principal. See [PLATFORM_INTEGRATION.md](PLATFORM_INTEGRATION.md).

## Principles

1. On-chain settlement is the only source of trading truth; the service never holds user keys and holds exactly one key of its own, which can only create pools.
2. The pool is the trader. Members hold shares; the leader's orders are placed by the `StrategyPool` contract, so gas is independent of member count.
3. Every off-chain fact that influences a decision is idempotent and reorg-aware: events keyed by `(chain, tx, log index)`, rewinds recompute derived rows, `finalized` only behind the reorg depth.
4. Room ↔ pool binding is server-side and leader-verified; user-writable metadata is never trusted.
5. Layering per Frame: handlers → business → repository, infrastructure only through Frame managers.

## On-chain

| Contract | Role |
|----------|------|
| `AssetVault` | Three-bucket escrow (free / reserved / claimable), market-scoped operators, `OPERATOR_ADMIN_ROLE` held only by `MarketFactory` and governance, `forceRelease` for revoked markets |
| `OrderBook` | Price-time CLOB; bounded fills per tx, O(1) cancel, exact reserve tracking, hinted insertion, self-trade skip that terminates |
| `MarketFactory` / `MarketRegistry` | List markets, scope operators, params and pause flags |
| `FeeRouter` | Taker / maker bps, protocol fee withdrawal to treasury |
| `StrategyPool` | Shares over NAV (quote buckets + base marked at last trade less 50 bps), permit deposits, redeem queue, permissionless inventory sale after 24 h, HWM performance fee, leader skin floor, pause / cap / leader replacement by governance |
| `PoolFactory` | `POOL_CREATOR_ROLE` creates one pool per room ref behind `FEATURE_STRATEGY_POOL` |
| `FeatureGate` | Settlement-affecting flags |
| `TimelockController` | Holds every admin role in production; the deployer keeps only the proposer role |

## Service (`apps/default`)

```text
cmd/            Frame bootstrap, setup mode (migrations, permission registration)
config/         env-tagged config; mem:// queues refused when deployed
service/app     Connect server, interceptors, CORS, rate limiter, readiness (DB + chain)
service/handlers  MarketService, PoolService, TradingService, LinkService, agent discovery JSON
service/business  markets, trading (prepare), pools (queries, performance, CreatePool), indexer, chat link, cards, links (SIWE)
service/repository  datastore.BaseRepository per model; transactional IndexStore
service/queues    chat.room.event.published subscriber
service/events    pool.event.indexed → cards
service/chat      ChatService client (Poster) + fake
pkg/chain       read-only chain access, ABIs, calldata preparer, redacted RPC errors, pool-creator signer
pkg/httpx       exact CORS, proxy-aware bounded rate limiter
```

Data: Postgres tables `markets`, `pools`, `pool_memberships`, `pool_events`, `nav_snapshots`, `fills`, `wallet_links`, `link_nonces`, `chat_facts`, `index_cursors`.

## Clients

- **Chat app module** (`stawilabs/chat`, `ui/lib/features/socialtrader`): the member experience.
- **Terminal** (`apps/socialtrader`): groups browser, pool detail with join / redeem and the leader panel, direct trading, portfolio. Web signs with an injected wallet; mobile is read-only until WalletConnect.
- **Agents**: `GET /v1/agent` discovery, then the same Connect procedures.

## Reliability and security levers

| Mechanism | Where |
|-----------|-------|
| Vault solvency and pool share invariants | Foundry invariant suites |
| Market pause, TVL caps, pool pause, leader replacement | on chain, governance |
| Fill cap per tx, dust cancel, hinted insertion | `OrderBook` |
| Reorg rewind with derived-state recompute, atomic cursor | indexer |
| Readiness = Postgres + chain RPC | `/readyz` |
| Exact CORS, proxy-aware rate limit with hard visitor cap | `pkg/httpx` |
| No credentials in errors or logs | `chain.RPCError`, handler error mapping |
| OpenTelemetry via Frame's Connect interceptor | metrics and traces by procedure |

## Related

[DESIGN.md](DESIGN.md) (original design), [superpowers/specs](superpowers/specs/) (group pool trading design), [GOVERNANCE_AND_OPS.md](GOVERNANCE_AND_OPS.md), [API.md](API.md).
