---
title: "Ship readiness"
description: "Deploy status and gates"
---

# Ship-ready status

**Date:** 2026-07-11  
**Verdict:** Ready to operate on **local/staging** and **Sonic testnet** (with funded deployer key). **Not** mainnet-uncapped until audit.

## What works (verified)

| Capability | Proof |
|------------|--------|
| On-chain spot CLOB (limit, IOC, cancel) | Foundry + e2e |
| Shared vault 3-bucket | Invariants |
| Multi-market factory | MarketFactory tests |
| Protocol revenue (taker fee → treasury) | `e2e-revenue.sh` fees > 0 + withdraw |
| Go API 3-layer + platform ports | Unit tests |
| AI Agent API | `/v1/agent*` live |
| Marketing site (1inch-inspired) | `/www/` |
| Flutter multiplatform app | analyze + build web |
| Documentation | ARCHITECTURE, MULTI_MARKET, AGENT_API, REVENUE, DEPLOY |

## How to run everything now

```bash
# Full automated proof (deploy + trade + fees + agent + marketing)
bash scripts/e2e-revenue.sh

# Marketing
open http://127.0.0.1:8080/www/

# Agent discovery
curl -s http://127.0.0.1:8080/v1/agent | jq .

# Flutter trading UI
cd apps/socialtrader && flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:8080
```

## Revenue today

- **0.10% taker fee** on quote notional  
- Withdraw via `FeeRouter.withdrawProtocolFees` to treasury  
- See [REVENUE.md](./REVENUE.md)

## AI / agent trading

- `GET /v1/agent` — single discovery document  
- `POST /v1/agent/orders/prepare` — limit / ioc / cancel  
- `POST /v1/agent/vault/prepare` — deposit stack  
- `GET /v1/agent/tools` — function-calling schemas  
- Docs: [AGENT_API.md](./AGENT_API.md)

## Sonic testnet

```bash
export RPC_URL=https://rpc.testnet.soniclabs.com
export CHAIN_ID=$(cast chain-id --rpc-url $RPC_URL)  # live RPC reports current id
export PRIVATE_KEY=0x…  # must hold testnet S (faucet)
export DEPLOY_MOCKS=true
cd contracts && forge script script/DeployLP1.s.sol:DeployLP1 \
  --rpc-url $RPC_URL --private-key $PRIVATE_KEY --broadcast
```

Automated CI cannot hold faucet keys; **deploy script + checklist are ready**. Local e2e is the continuous revenue proof.

## Mainnet

Blocked only by: audit, multisig, real USDC/wS addresses, ops monitoring.  
Process: [DEPLOY_CHECKLIST.md](./DEPLOY_CHECKLIST.md).

## Definition of done (this iteration)

- [x] Documented  
- [x] Revenue path proven end-to-end  
- [x] Agent-friendly APIs  
- [x] Marketing website  
- [x] Multi-market extensible  
- [x] Local deploy-ready  
- [x] Testnet path documented & RPC verified  
- [ ] Mainnet public uncapped (after audit)
