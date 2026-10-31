# Feature flags

## Two layers

| Layer | Purpose | Source |
|-------|---------|--------|
| On-chain `FeatureGate` | Settlement-affecting features | Contract admin |
| API flags | Client UX / route enablement | `FEATURE_FLAGS_JSON` env or admin API (later) |

## LP-1.0 defaults

- `trading=true`
- `social=false`, `copy=false`, `referrals=false`
- Stub routes return `501 FEATURE_DISABLED`

## Enable social (L2) later

1. Implement handlers behind same paths
2. Set API flag `social=true`
3. No OpenAPI path renames

## Enable StrategyPool (L3)

1. Deploy/init pool factory
2. On-chain `FEATURE_STRATEGY_POOL=true`
3. API `copy=true`
4. Keeper as needed for redeem queue
