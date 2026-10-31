# Ship-ready status

**Date:** 2026-11-01  
**Verdict:** the 2026-07-12 verdict is withdrawn. The 2026-11-01 audit (baseline commit `bf0612e`) found
the product had no pool or copy mechanism and the "verified performance" claim unimplemented. Status now
tracks two plans:

- Contracts: `docs/superpowers/plans/2026-11-01-pool-contracts.md` (Tasks 1–6 and 8 done: StrategyPool,
  PoolFactory, keyless deploy; Task 7 invariants in progress). Audit closure items for OrderBook, AssetVault
  and DeployLP1 are listed in `docs/superpowers/specs/2026-11-01-group-pool-trading-design.md` §5.3.
- Service and app: `docs/superpowers/plans/2026-11-01-socialtrader-service.md`.

**Target:** Sonic testnet (chain id 14601) with `USE_TIMELOCK=true`; mainnet after external audit of the
pool contracts.

## Production gates closed (2026-07 revision, still in force)

| Gate | Status |
|------|--------|
| Market-scoped vault operator (no cross-market reserve theft) | Done |
| Taker pays taker fee on buys; maker keeps full notional (maker fee only reduces proceeds) | Done |
| FeatureGate enforces matching | Done |
| Price tick grid | Done |
| Fill commitment prune | Done |
| Deploy optional Timelock + separate pauser | Done |
| API readyz requires live RPC | Done |
| Book reads fail loud (no wrong-market fallback) | Done |
| `/metrics` Prometheus + rate limits + body limit | Done |
| `/v1/system/solvency` continuous check | Done |
| Fill indexer + `/v1/leaderboard` + verification tiers | Done |
| Profiles memory store `/v1/profiles` | Done |
| Flutter discover uses real leaderboard (no demo ranks) | Done |
| CI includes e2e-revenue | Done |

## What works (verified)

| Capability | Proof |
|------------|--------|
| On-chain spot CLOB (limit, IOC, cancel) | Foundry + e2e |
| Shared vault 3-bucket + market-scoped reserves | Invariants + isolation tests |
| Multi-market factory with scoped operators | MarketFactory tests |
| Protocol revenue (taker fee → treasury) | `e2e-revenue.sh` |
| Go API 3-layer + platform ports + metrics | Unit + e2e |
| AI Agent API | `/v1/agent*` |
| Leaderboard from OrderMatched | `/v1/leaderboard` |
| Marketing site | `/www/` |
| Flutter multiplatform app | analyze + trade UX |

## How to run

```bash
export PATH="$HOME/.foundry/bin:$PATH"
bash scripts/e2e-revenue.sh

# Production-shaped local API
ADDRESSES_FILE=contracts/deployments/local/addresses.json \
  RPC_URL=http://127.0.0.1:8545 \
  CORS_ORIGINS='*' \
  go run ./services/api/cmd/api

curl -s localhost:8080/readyz
curl -s localhost:8080/v1/system/solvency
curl -s localhost:8080/metrics | head
curl -s localhost:8080/v1/leaderboard | jq .
```

## Mainnet deploy (gated)

```bash
export USE_TIMELOCK=true
export TIMELOCK_MIN_DELAY=86400
export DEPLOY_MOCKS=false
export USDC=0x… WS=0x…
export PAUSER=0x…   # hot ops key
export TREASURY=0x… # multisig
export ADMIN=0x…    # deployer / proposer
export POOL_CREATOR=0x… # socialtrader service principal (POOL_CREATOR_ROLE only); optional
forge script script/DeployLP1.s.sol:DeployLP1 --rpc-url $RPC --broadcast
```

Still required before uncapped mainnet:

1. External audit (Vault, OrderBook, FeeRouter, Factory, Registry, StrategyPool, PoolFactory)  
2. Multisig owns timelock proposers  
3. Conservative TVL caps + monitoring on `socialtrader_solvency_fail_total`  
4. Legal / geo disclaimers  

## Definition of done

- [x] Correct fee incidence  
- [x] Operator isolation  
- [x] Observability + readiness  
- [x] On-chain leaderboard path  
- [x] Local + CI e2e revenue  
- [x] Audit findings on OrderBook / AssetVault / deploy closed with regression tests  
- [x] StrategyPool + PoolFactory with unit, e2e and deploy tests  
- [ ] StrategyPool invariants green  
- [ ] External audit  
- [ ] Mainnet uncapped  
