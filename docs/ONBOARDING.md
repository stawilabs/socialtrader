# Onboarding users (LP-1.0 MVP)

This document is the **operator runbook** to go from empty machine → live trading UI that can onboard wallets and earn taker fees.

## What users can do today

1. Connect wallet (MetaMask → Anvil / Sonic)
2. Mint mock USDC/wS (**local only** — mock faucet)
3. Approve + deposit into `AssetVault`
4. Place **limit** and **IOC** orders on **S/USDC** on-chain CLOB
5. See order book + vault balances (free / reserved / claimable)
6. Claim maker proceeds → free → withdraw
7. Protocol earns **0.10% taker fee** on quote notional (treasury via `FeeRouter`)

## Local MVP (5 minutes)

### Prerequisites

- Go 1.22+
- Foundry (`forge`, `cast`, `anvil`)
- Browser + MetaMask

### Boot

```bash
export PATH="$HOME/.foundry/bin:$PATH:$HOME/code/flutter/bin"
cd /path/to/socialtrader

# Terminal A — anvil
anvil --port 8545 --chain-id 31337

# Terminal B — deploy
cd contracts
forge script script/DeployLP1.s.sol:DeployLP1 \
  --rpc-url http://127.0.0.1:8545 \
  --private-key 0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80 \
  --broadcast -vv
# Ensure contracts/deployments/local/addresses.json matches deploy logs

# Terminal C — API
cd services/api
export RPC_URL=http://127.0.0.1:8545 CHAIN_ID=31337
export ADDRESSES_FILE=../../contracts/deployments/local/addresses.json
go run ./cmd/api

# Terminal D — Flutter UI (single codebase: web / mobile / desktop)
cd apps/socialtrader
flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:8080
# also: -d linux | -d android | -d macos …
```

### MetaMask → Anvil

- Network: RPC `http://127.0.0.1:8545`, chain id `31337`, symbol `ETH`
- Import anvil account #0 private key:  
  `0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80`

### First trade flow (Flutter UI — Invo-style)

1. **Discover** — live S/USDC ticker + trader cards  
2. **Connect** (web: MetaMask; mobile/desktop: address for portfolio until WC)  
3. **Portfolio** — Mint → Approve → Deposit  
4. **Trade** — Limit / IOC on the on-chain book  
5. **Claim** claimable USDC after fills  
6. **Feed** — gated until `social` flag (same app)

### First trade flow (CLI)

See smoke path used in CI development — deposit + `placeLimit` via `cast` against deployed `OrderBook`.

## Making money (protocol revenue)

| Source | LP-1.0 |
|--------|--------|
| Taker fee | **10 bps** of quote notional (configurable, hard-capped) |
| Maker fee | 0 bps default |
| Withdrawal | `FeeRouter.withdrawProtocolFees(token, amount)` → treasury |
| Sonic FeeM | Register contracts later for gas rebate (optional) |

Fees accumulate in `AssetVault.protocolFees` and are pulled by FeeRouter (role `FEE_CLAIMER_ROLE`).

## Security posture (MVP)

- Non-custodial: users sign txs; API only suggests calldata
- Three-bucket vault solvency invariants tested
- Open-order caps, min notional, lot size, STP
- Market pause + deposit/withdraw pause
- TVL caps configurable per token
- Extension stubs return 501 (social/copy) until enabled

## What is intentionally not live yet

- Social feed / follow
- StrategyPool copy trading
- Production USDC/wS (use env `DEPLOY_MOCKS=false` + real addresses)
- Sonic mainnet deploy scripts with multisig (use same DeployLP1 with env vars)
- Full indexer persistence (API reads chain live via eth_call)

## Sonic testnet / mainnet-beta

```bash
export DEPLOY_MOCKS=false
export USDC=0x...
export WS=0x...
export ADMIN=0x...
export TREASURY=0x...
export TVL_CAP_USDC=100000000000   # 100k USDC 6 dec example
forge script script/DeployLP1.s.sol:DeployLP1 --rpc-url $SONIC_RPC --broadcast --private-key $PK
```

Then point API `RPC_URL` + `ADDRESSES_FILE` at that deployment. Keep **TVL caps low** until audit.

## Tests before any public onboard

```bash
make ci                 # contracts + go race + openapi
forge test              # 55+ tests including MarketE2E + vault invariants
```

## Support checklist

- [ ] Pause matching drill: `MarketRegistry.setMatchingPaused`
- [ ] TVL cap set
- [ ] Treasury address correct
- [ ] Seed liquidity (place asks/bids from ops wallet)
- [ ] Status page / in-app degraded banner (system/status)

## Publishing the protos (maintainers)

The service's protos live in `proto/` and the Go they generate is vendored in
`gen/go` (that is what the build uses; see `proto/buf.gen.go.yaml`). The
module is also published to the Buf Schema Registry as
`buf.build/stawi/socialtrader` so other services and SDKs can depend on it.

Publishing happens from CI, never from a laptop:

1. Make sure `cd proto && buf lint` is clean and the generated Go is
   committed (`buf generate --template buf.gen.go.yaml` then `goimports -w gen/go`).
2. Create a BSR token for the `stawi` organisation (buf.build → Settings →
   API tokens) and store it as the repository secret `BUF_TOKEN`.
3. Tag the release: `git tag v1.2.3 && git push origin v1.2.3`.

The `buf-push` job in `.github/workflows/ci.yml` runs only on `v*` tags and
only when `BUF_TOKEN` is set; it lints and pushes `proto/` with
`bufbuild/buf-action`. Without the secret the job logs "skipping" and the
release is unaffected. Consumers then pin
`buf.build/gen/go/stawi/socialtrader/{protocolbuffers,connectrpc}/go` at the
pushed commit, exactly as this repository pins the chat module.
