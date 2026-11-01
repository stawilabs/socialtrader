# Governance, ops & reliability

## Roles (on-chain)

| Role | Where | Powers |
|------|-------|--------|
| DEFAULT_ADMIN | Vault, Fees, Registry, Factory, PoolFactory, FeatureGate | Grant roles, set hooks, `forceRelease` |
| PAUSER | Vault | Pause deposits/withdrawals/claim |
| MARKET_ADMIN | Vault, Registry, Factory | Token allowlist, TVL, create markets |
| OPERATOR_ADMIN | Vault | Bind or unbind an OrderBook to a market's funds. Held by `MarketFactory` and governance only; never by a key |
| MARKET_OPERATOR | Vault | OrderBooks only — reserve/settle |
| POOL_CREATOR | PoolFactory | Create pools (`createPool`). Granted to the socialtrader service principal via `POOL_CREATOR` env; cannot move funds |
| Pool admin | each StrategyPool | Pause, set TVL cap, lower performance fee, replace leader while paused. Set by `PoolFactory.poolAdmin` = governance |
| FEE_ADMIN / FEE_CLAIMER | FeeRouter / Vault | Fee schedule, pull protocol fees |
| FEATURE_ADMIN | FeatureGate | Settlement feature flags |

**Production:** deploy with `USE_TIMELOCK=true` so DEFAULT_ADMIN moves to `TimelockController`. Set `PAUSER` to a hot ops key. Multisig should own timelock proposers. `FEATURE_STRATEGY_POOL` is off unless `DEPLOY_MOCKS=true`; governance enables it through the timelock when pools go live.

**Stranded reserves runbook:** if a market's operator is revoked (`setMarketOperator(..., false)`) while orders rest, user funds stay in `reserved`. Governance returns them with `AssetVault.forceRelease(user, token, marketId, amount)`; it reverts `OperatorStillActive` while any operator is bound to that market, so it can never undercut a live book.

## Progressive risk controls

1. Low TVL caps at launch  
2. Single market → multi-market via factory  
3. Pause matching per market without stopping claims/withdraws (when safe)  
4. Audit before raising caps / public copy  

## Observability targets

| Signal | Alert |
|--------|-------|
| vault ERC20 vs liability divergence | P1 |
| indexer lag (when enabled) | P1/P2 |
| empty top-of-book on primary market | P2 |
| API 5xx rate | P2 |
| failed prepare-tx spike | P3 |

## Documentation map

| Doc | Audience |
|-----|----------|
| DESIGN.md | Product + protocol design |
| ARCHITECTURE.md | Engineers — system structure |
| MULTI_MARKET.md | Listing new pairs |
| PLATFORM_INTEGRATION.md | Auth/profile/chat/notify/payments |
| API.md | Client developers |
| ONBOARDING.md | Operators launching local/testnet |
| runbooks/* | Incidents |

## Adding a feature (process)

1. Spec in docs (or ADR under docs/adrs/)  
2. Port or market extension — not a one-off fork  
3. Tests (Foundry / Go table-driven / Flutter widget)  
4. OpenAPI / Flutter screens  
5. Feature flag if user-facing  
6. Runbook if operational  
