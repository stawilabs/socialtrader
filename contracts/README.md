# Contracts

Foundry project for SocialTrader on-chain components.

## LP-1.0 (implemented)

| Contract | Path | Tests |
|----------|------|-------|
| `AssetVault` | `src/vault/AssetVault.sol` | unit + invariant |
| `FeatureGate` | `src/upgrade/FeatureGate.sol` | unit + fuzz |
| `NoopHook` | `src/hooks/NoopHook.sol` | via deposit hook |

## Commands

```bash
export PATH="$HOME/.foundry/bin:$PATH"
forge test -vv
forge test --match-path 'test/invariants/*' -vv
forge script script/DeployLP1.s.sol --rpc-url $RPC_URL --broadcast
```

## Invariants

- `invariant_vaultSolvency` — ERC20 balance == user liability + protocol fees
- `invariant_bucketSumEqualsLiability` — sum(free+reserved+claimable) == totalUserLiability
- `invariant_protocolFeesBounded`

## Next (S2+)

OrderBook place/cancel/match, FeeRouter, MarketRegistry, profiles.
