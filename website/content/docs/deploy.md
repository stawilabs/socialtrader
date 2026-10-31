---
title: "Deploy checklist"
description: "Local testnet mainnet"
---

# Deploy checklist — ready for use

## A. Local / CI (must pass before any public network)

```bash
make ci
bash scripts/e2e-revenue.sh
```

Expected: **E2E REVENUE PATH PASSED**, agent API OK, fees accrued.

## B. Staging (Anvil long-running or dedicated VM)

| Step | Command / action |
|------|------------------|
| Chain | `anvil --port 8545 --chain-id 31337` |
| Deploy | `make anvil-deploy` / e2e script |
| API | `make website` then `MARKETING_DIR=website/public ADDRESSES_FILE=… RPC_URL=… go run ./cmd/api` |
| UI | `cd apps/socialtrader && flutter run -d chrome --dart-define=API_BASE_URL=…` |
| Marketing | Hugo: `make website` → `http://host:8080/www/` or `make website-serve` |
| Agent | `curl host:8080/v1/agent` |

## C. Sonic testnet

Verified RPC (2026-07-11): `https://rpc.testnet.soniclabs.com` → **chain id 14601**.

```bash
export RPC_URL=https://rpc.testnet.soniclabs.com
export CHAIN_ID=$(cast chain-id --rpc-url $RPC_URL)  # expect 14601
export PRIVATE_KEY=0x…   # funded with testnet S (faucet: testnet.soniclabs.com)
export ADMIN=0x…
export TREASURY=0x…
export DEPLOY_MOCKS=true   # mock USDC/wS until real stables on testnet

cd contracts
forge script script/DeployLP1.s.sol:DeployLP1 \
  --rpc-url $RPC_URL --private-key $PRIVATE_KEY --broadcast -vv
```

Save addresses to `contracts/deployments/sonic-testnet/addresses.json`.

Fund deployer via [Sonic faucet](https://testnet.soniclabs.com/) / builder channels.

Re-run smoke:

```bash
RPC_URL=$RPC_URL API_URL=http://127.0.0.1:8080 bash scripts/e2e-revenue.sh
# or manual cast trades against testnet addresses
```

## D. Mainnet (only after C soak)

| Gate | Required |
|------|----------|
| Audit | Vault + OrderBook + FeeRouter + Factory |
| Multisig | Admin, pauser, fee claimer |
| Real tokens | Canonical USDC, wS — `DEPLOY_MOCKS=false` |
| TVL caps | Conservative |
| Monitoring | Solvency + lag alerts |
| Legal | Geo / disclaimers on marketing site |

```bash
export DEPLOY_MOCKS=false
export USDC=0x… WS=0x…
export RPC_URL=https://rpc.soniclabs.com
# forge script … --broadcast
```

## E. “We can deploy for use” definition

System is **ready** when:

1. `make ci` green  
2. `scripts/e2e-revenue.sh` green (revenue path)  
3. Agent discovery + prepare work without human UI  
4. Marketing site loads and shows live markets from API  
5. Flutter app connects and places orders (web + MetaMask)  
6. Docs cover agent, multi-market, platform ports, ops  
7. Testnet deploy either completed **or** blocked only on faucet funding (script ready)

Item 7: if no funded testnet key in CI, local anvil e2e is the automated proof; testnet is one funded-key command away.
