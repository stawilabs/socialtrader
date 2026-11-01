# Architecture

Professional modular layout for **scale, multi-market growth, and platform reuse**
(profile, auth, notifications, payments, chat).

## Principles

1. **On-chain settlement is the source of trading truth** (CLOB + vault).
2. **Off-chain social / identity / chat / notifications** plug in via ports — no hard coupling.
3. **Three-layer Go services**: handlers → business → repository/chain (Frame-compatible).
4. **Multi-market by construction**: one `OrderBook` per pair; catalog is data, not code.
5. **Non-custodial**: API prepares calldata; wallets sign; never custody user keys.

## System context

```text
┌─────────────────────────────────────────────────────────────┐
│  Flutter (single codebase: web / mobile / desktop)           │
└───────────────────────────┬─────────────────────────────────┘
                            │ HTTPS /v1/*
┌───────────────────────────▼─────────────────────────────────┐
│  Go modular monolith (services/api)                           │
│  handlers → business → repository | chain readers             │
│  platform ports: Auth | Profile | Notify | Payments | Chat    │
└───────┬─────────────────┬───────────────────┬───────────────┘
        │                 │                   │
   Sonic CLOB        PostgreSQL*         NATS* / Valkey*
   + StrategyPool    (indexer later)     (events later)
   (multi-market)

* Wired when Frame/datastore enabled; LP-1.0 can run chain-direct.
```

## Go package layout (golang-patterns)

```text
services/api/
  cmd/api/                 # process entry (Frame service later)
  internal/
    handlers/              # HTTP only — validation, status codes
    business/              # domain orchestration
    repository/            # market catalog (+ future BaseRepository)
    models/                # domain types
    chain/                 # eth_call + ABI encode (adapter)
    platform/              # ports for shared platform services
    flags/                 # UX feature flags
  openapi/                 # public contract
```

### Layer rules

| Layer | May depend on | Must not |
|-------|---------------|----------|
| handlers | business, flags, DTOs | chain ethclient, raw SQL |
| business | repository, platform, chain preparer | HTTP |
| repository | models, DB/config | business rules |
| platform | external SDKs only behind interface | trading logic |

### Frame / Antinvestor alignment

| Concern | Target integration |
|---------|-------------------|
| Service lifecycle | `frame.v2` service + health |
| Logging | `util.Log(ctx)` (slog used until Frame entrypoint) |
| Datastore | `datastore.BaseRepository` for market catalog / indexer tables |
| Cache | Valkey via `cache.Manager` for book snapshots |
| Queue | NATS JetStream for indexer → leaderboard → notifier |
| Auth | `security` + common interceptors; `platform.AuthPort` |
| Profile | antinvestor profile Connect → `platform.ProfilePort` |
| Notifications | antinvestor notification → `platform.NotificationPort` |
| Chat | stawilabs/chat gateway → `platform.ChatPort` |
| Payments | on-ramp only (never vault keys) → `platform.PaymentPort` |

LP-1.0 ships **Noop** implementations so trading runs standalone. Swap implementations without changing `business.TradingService`.

## Group pools (StrategyPool)

A chat group trades as one on-chain identity. `PoolFactory.createPool` (callers holding `POOL_CREATOR_ROLE`,
behind `FEATURE_STRATEGY_POOL`) deploys one `StrategyPool` per group and market. Members deposit quote and
receive shares; the pool itself holds the funds in `AssetVault` and the leader places orders on the
`OrderBook` through it, so the vault needs no new roles and gas does not grow with member count. NAV is the
pool's quote buckets plus base inventory marked at the book's last trade price less 50 bps. Redeems pay from
free quote or queue until inventory is sold; after 24 hours anyone may sell inventory for the queue.
Governance (the pool admin, set by the factory to the timelock) can pause, cap TVL, lower the fee and
replace the leader while paused. Design: `docs/superpowers/specs/2026-11-01-group-pool-trading-design.md` §5.

## Multi-market model

See **[MULTI_MARKET.md](./MULTI_MARKET.md)**.

- On-chain: `MarketFactory.createMarket` → new `OrderBook` + `MarketRegistry` row.
- Off-chain: `MarketRepository.Upsert` / addresses.json markets map.
- API: `GET /v1/markets`, `GET /v1/markets/{id}/book`, prepare with `market` param.

## Reliability

| Mechanism | Status |
|-----------|--------|
| Vault solvency invariants | Foundry |
| Market-scoped reserves / operators | On-chain (no cross-book debit) |
| Taker-pays fee incidence | On-chain settleFill |
| Non-custodial prepare-tx | Enforced |
| Market pause / TVL caps | On-chain |
| Pool share accounting, payout bound, vault solvency under pool trading | Foundry invariants |
| Stranded reserves after operator revoke | `AssetVault.forceRelease` (governance only) |
| Feature flags | API + FeatureGate (matching gated) |
| Graceful shutdown | API main |
| Structured JSON logs | slog |
| Prometheus `/metrics` | Live |
| Readyz = live RPC | Live |
| Solvency poll `/v1/system/solvency` | Live |
| Fill indexer + leaderboard | In-process log poller |
| Rate limit + max body | Middleware |
| CORS / timeouts | API server |
| Per-market RPC readers | Isolated eth_call; no cross-market fallback |

## Security boundaries

```text
User wallet ──sign──► OrderBook / AssetVault (Sonic)
     ▲
     │ prepare calldata only
API ─┘

Platform auth ──► session / profile (off-chain)
Chat / Notify ──► side channels (never move vault funds)
Payments ──► fiat on-ramp to user wallet (not protocol custody)
```

## Extensibility checklist (new capability)

1. Prefer **new market** via factory (not fork contracts).
2. Prefer **new port method** under `platform/` for cross-service features.
3. Prefer **feature flag** before removing stubs.
4. Prefer **event on NATS** before synchronous cross-service calls.
5. Document in `docs/` and OpenAPI before shipping clients.

## Related docs

- [MULTI_MARKET.md](./MULTI_MARKET.md)
- [PLATFORM_INTEGRATION.md](./PLATFORM_INTEGRATION.md)
- [ONBOARDING.md](./ONBOARDING.md)
- [DESIGN.md](./DESIGN.md) (product + protocol design freeze)
- [runbooks/](./runbooks/)
