# Onboarding

## Prerequisites

Foundry (`forge`, `anvil`, `cast`), Go (version in `go.mod`), Docker (Postgres via compose and testcontainers), Flutter stable, `buf` only if you change protos.

## One command

```bash
export PATH="$HOME/.foundry/bin:$PATH"
bash scripts/e2e-revenue.sh
```

The script starts Anvil if needed, deploys the stack with `POOL_CREATOR` set to the first Anvil account, trades once so fees accrue, starts Postgres from `deploy/compose/docker-compose.yml`, builds `apps/default`, runs its `setup` mode (migrations), starts it on `API_PORT` (default 18081), checks the agent and Connect surfaces, creates a pool with `cast`, deposits as a member, and asserts the service indexed all of it. It ends with `E2E REVENUE PATH PASSED`.

## Run the service by hand

```bash
docker compose -f deploy/compose/docker-compose.yml up -d postgres
export DATABASE_URL=postgres://socialtrader:socialtrader@127.0.0.1:5432/socialtrader
export CHAIN_RPC_URL=http://127.0.0.1:8545 CHAIN_ID=31337
export ADDRESSES_FILE=contracts/deployments/local/addresses.json
export INDEXER_START_BLOCK=0
go run ./apps/default/cmd setup    # migrations and permission registration
go run ./apps/default/cmd          # serve
```

Environment: `ADDRESSES_FILE`, `CHAIN_RPC_URL`, `CHAIN_ID`, `INDEXER_START_BLOCK`, `INDEXER_POLL_SECONDS`, `INDEXER_REORG_DEPTH`, `CORS_ORIGINS` (exact origins, or `*` alone), `TRUSTED_PROXY_CIDRS`, `QUEUE_CHAT_ROOM_EVENTS_NAME` / `QUEUE_CHAT_ROOM_EVENTS_URI` (`mem://` is refused in staging and production), `CHAT_SERVICE_URI`, `CHAT_SERVICE_WORKLOAD_API_TARGET_PATH`, `POOL_CREATOR_KEY_FILE` (empty disables `CreatePool`), `NAV_CARD_INTERVAL_SECONDS`. Frame's own database, OIDC and telemetry variables apply as well.

## Terminal app

```bash
cd apps/socialtrader
flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:18081
```

Web signs with an injected wallet (MetaMask). Mobile and desktop are read-only until WalletConnect lands.

## Sonic testnet (chain id 14601)

```bash
export RPC_URL=https://rpc.testnet.soniclabs.com
export PRIVATE_KEY=0x…  ADMIN=0x…  TREASURY=0x…  PAUSER=0x…  POOL_CREATOR=0x…
export DEPLOY_MOCKS=true            # mock USDC/wS until canonical tokens exist on testnet
cd contracts && forge script script/DeployLP1.s.sol:DeployLP1 --rpc-url $RPC_URL --private-key $PRIVATE_KEY --broadcast -vv
```

Write the printed addresses to an `addresses.json` (same shape as the local one) and point `ADDRESSES_FILE` at it. For production shape add `USE_TIMELOCK=true`: every admin role moves to a self-administered `TimelockController` and the deployer keeps only the proposer role.

## Tests

```bash
make ci                                  # everything CI runs
cd contracts && forge test               # 147 tests incl. vault and pool invariants
go test ./... -race -count=1 -p 1        # needs Docker
cd apps/socialtrader && flutter test
```
