# Onboarding

## Prerequisites

Foundry 1.8.7 (`foundryup -i 1.8.7`; CI pins the same release and `make contracts-test` refuses older ones, because the order book gas tests depend on forge 1.8's storage-gas accounting), Go (version in `go.mod`), Docker (Postgres via compose and testcontainers), Flutter stable, `buf` only if you change protos.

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

Web signs with an injected wallet (MetaMask). Mobile and desktop sign over WalletConnect
(Reown AppKit, `reown_appkit` 1.9.0) when the build carries a Reown cloud project id:

```bash
flutter run -d <device> \
  --dart-define=API_BASE_URL=http://<host>:18081 \
  --dart-define=WALLETCONNECT_PROJECT_ID=<your reown project id>
```

Without `WALLETCONNECT_PROJECT_ID` the app falls back to read-only (paste an address for portfolio views).
The project id is build-time configuration: never commit one. The wallet returns to the app through the
`org.stawi.socialtrader://wc` deep link, registered in `android/app/src/main/AndroidManifest.xml`; when an
iOS target is added (`flutter create --platforms=ios .`), add the same scheme under `CFBundleURLTypes` and
list the wallet schemes you want detected under `LSApplicationQueriesSchemes` in `ios/Runner/Info.plist`.
`sendPrepared` asks the wallet to switch chains when the session is not on the transaction's `chainId`;
only Sonic (146) and Sonic testnet (14601) are registered, so a local anvil chain stays web-only.
If the Reown relay cannot be reached (wrong project id, no network) the connect attempt fails after
20 seconds with an error naming `WALLETCONNECT_PROJECT_ID` instead of spinning.

Android debug build, installable on an emulator (`flutter emulators`, or `avdmanager`):

```bash
flutter build apk --debug --dart-define=API_BASE_URL=http://10.0.2.2:18081 \
  --dart-define=WALLETCONNECT_PROJECT_ID=<your reown project id>
adb install -r build/app/outputs/flutter-apk/app-debug.apk
```

`10.0.2.2` is the emulator's alias for the host. `android/build.gradle.kts` lifts every plugin module
to compileSdk 36 and drops ProGuard files that pub packages reference but do not ship; without that
the `coinbase_wallet_sdk` module pulled in by `reown_appkit` fails the build under AGP 9.

## Joining a group (how the apps commit funds)

A member's deposit pulls the quote asset with `transferFrom`, so it needs an allowance. Both apps
make this two wallet prompts with no extra step for the person:

1. `PoolService/PreparePoolApproval {pool, assets}` returns `quote.approve(pool, assets)`; the wallet sends it.
2. `PoolService/PreparePoolDeposit {pool, assets, receiver, owner}` is retried every two seconds. With
   `owner` set and no permit the service reads the owner's allowance on chain and answers
   `failed_precondition` until it covers `assets`, so a deposit that would revert is never prepared.
   Once it is prepared, the wallet sends it and the membership appears when the indexer sees the event.

`scripts/e2e-revenue.sh` exercises exactly this path through the API (the refusal before the approval
is asserted). Clients that hold an EIP-2612 permit can skip step 1 by passing `permit` instead.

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
cd contracts && forge test               # 159 tests incl. vault and pool invariants (forge 1.8 counts each invariant suite once)
go test ./... -race -count=1 -p 1        # needs Docker
cd apps/socialtrader && flutter test
cd apps/socialtrader && flutter test --platform chrome test/core/wallet/wallet_web_test.dart   # injected-wallet bridge, needs Chrome
```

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
