# Ship readiness

**Re-verified:** 2026-11-01 against commit `6ad7972` (fresh `git clone --recurse-submodules`, then `make ci` and `scripts/e2e-revenue.sh`, both passing: 166 Foundry under forge 1.7.1, 10 Go packages under `-race`, lint 0, govulncheck 0, 69 Flutter, e2e `member_shares=1000000`). Commits after it (Foundry pin, pool approval gate, web wallet bridge, pool refresh) are verified by GitHub Actions on `main`: run 41283067176 at `07d5902` passed contracts, go, flutter (including the browser-platform wallet test) and e2e-revenue. The chat fork was verified independently at `e247626` (clean tree; `make lint` 0 issues; `make test` 0 failures; `flutter analyze` clean; `flutter test` 2368 passed) and its vendored protos and generated Dart match the service protos at the final commit.

**Found by the release re-verification from a clean clone:** the wallet-link nonce tests pinned the service clock at 2026-11-01 12:00 UTC while the nonce repository judged expiry by the database host's wall clock, so the suite passed until 12:10 UTC that day and failed on every run after it. Expiry is now judged by the service clock end to end (`Consume`/`ConsumeLatest` take the caller's `now`), and the repository tests use a fixed clock so they are deterministic at any time of day.

**Found by the chat fork's push security review:** a room's pool binding could only be cleared by the leader who made it, so a leader demoted or removed from the room left an unrevocable binding. The chat fork now lets the room's administrators clear a binding once its leader no longer holds admin authority in the room, and keeps refusing them while the leader does (regression test).

**Found by driving the web build in a real browser:** the injected-wallet bridge handed `ethereum.request` a one-element array instead of the request object (a `callMethod` misuse), so every MetaMask call would have failed with "Invalid request"; the 69 Flutter tests never ran that file because it only compiles on the web. Fixed; a browser-platform test (`flutter test --platform chrome`, run by `make ci` and CI) now pins the call shape for connect, `personal_sign` and `eth_sendTransaction`.

**Found in the same browser run:** after joining, the pool header kept the NAV and member count from the groups list because the screen reused that snapshot instead of fetching the pool; it now always fetches the pool on open and refresh and updates the list entry (regression test). The member's own position was already live.

**Found while preparing the browser walk-through of the join flow:** neither app approved the quote token before the pool deposit, so a member's first Commit would have reverted on allowance (the e2e had approved with `cast` behind the apps' back). The service now prepares the approval (`PreparePoolApproval`) and refuses to prepare a deposit for a named `owner` until that owner's allowance covers the amount (`failed_precondition`); both apps send the approval, wait on that gate, then send the deposit, with a bounded wait and a clear message if the approval is still pending. Go, terminal and chat-fork tests cover the sequence, the gate, the timeout and non-gate errors; the e2e asserts the refusal before the approval and the success after it.

**Found by the first GitHub Actions run on `main`:** CI installed forge 1.8.7 (the floating `stable`) while the local gate ran 1.7.1. Forge 1.8 charges cold storage reads that 1.7 under-reported, so the hinted-insertion gas test, written against absolute 1.7 figures, failed in CI with 158 of 159 passing. The test now pins the property instead (a hinted insert costs the same at depth 30 and depth 180; the unhinted walk grows with depth), CI and `make contracts-test` are pinned to forge 1.8.7, and the suite passes on that release (159 tests; forge 1.8 counts an invariant suite once where 1.7 counted each invariant).

**Found by the final gate and fixed in `6ad7972`:** a fresh chain with a Postgres volume from an earlier run left the indexer reporting "chain unavailable" forever while `/readyz` stayed healthy. A missing block at the cursor is now handled as a reorg; a database that belongs to another chain fails with `cursor reset required`. Regression tests cover both; the e2e recreates its schema per run.

**Device-level check (Android 35 emulator, Pixel 6 profile):** the terminal debug APK installs and launches, selects the WalletConnect backend, lists the pools indexed by the live service, opens the Reown wallet picker and renders a pairing QR. Completing a signature needs a real Reown project id and a wallet app, which are user-owned. The chat fork's Android debug APK assembles with WalletConnect enabled once a Firebase `google-services.json` is supplied (upstream requirement, gitignored; a placeholder was used for the build check and not committed), installs on the same emulator and reaches its sign-in screen without a crash; sign-in and the group join flow need the chat backend and identity provider of a real environment.

**Verdict:** **READY WITH CONDITIONS** for Sonic testnet (chain id 14601) and local Anvil with mock tokens. **NOT READY** for mainnet or any real funds until the conditions below are met.

## Verification table

| Section | Audit result (baseline `bf0612e`) | Now | Evidence |
|---|---|---|---|
| Requirements | FAIL 9/14 | PASS 14/14 | Pools, verified performance (NAV series with tier), timelock governance, CI, honest clients all implemented; see commits since baseline |
| Assumptions | FAIL (7 unstated) | PASS | Single-RPC outage → `/readyz` 503; reorgs rewind derived state; proxy trust explicit via `TRUSTED_PROXY_CIDRS`; dust fills cancelled; operator revoke has `forceRelease`; state in Postgres |
| Scalability | FAIL (5) | PASS | Fill cap per tx, O(1) cancel, hinted insertion, no metric cardinality (OTel by procedure), transactional indexer batches |
| Failure modes | FAIL (6) | PASS | Self-trade skip terminates; paused market refuses crossing orders; reorg-aware indexer with atomic cursor; errors surfaced to clients with real reasons |
| Data integrity | PASS with notes | PASS | Exact reserve tracking; `(chain, tx, log)` idempotency; share invariants; prepare endpoints return exact ABI encodings |
| Security | FAIL (8) | PASS | `OPERATOR_ADMIN_ROLE` split and keyless timelock deploy (tested); no unauthenticated writes; SIWE-bound wallet links; exact CORS; spoof-proof rate limit with hard cap; redacted RPC errors; service holds only the pool-creator key |
| Operations | FAIL (9) | PASS | Committed, submodules pinned, clean clone builds; CI covers contracts, Go (race + testcontainers), govulncheck, OpenAPI, Flutter, e2e; Dockerfile (static, non-root, migrations); `setup` mode; pinned and checksummed shared Makefile |

Test counts at the verified commit: Foundry 166 (unit, e2e, vault invariants, pool invariants with adversarial actions: wash trades, hostile inventory sales, queue spam, leader replacement); Go 10 packages under `-race` with testcontainers; golangci-lint 0; govulncheck 0; Flutter terminal 69; chat-fork module 100+ (2368 total in that app).

## Proven by code, not claimed

- Admin drain path: closed, covered by `test/unit/VaultGovernance.t.sol` and `test/script/DeployLP1.t.sol` (deployer holds no role under the timelock).
- Self-trade infinite loop, unbounded fills, cancel orphaning, reserve rounding leak: `test/unit/OrderBookHardening.t.sol`.
- Pool skin-floor evasion through the redeem queue (found by the new invariant suite): `test/unit/StrategyPoolRedeem.t.sol`.
- Reorg rewinds recompute pools and memberships and move the cursor atomically: `apps/default/service/business/indexer_test.go`.
- Adversarial pool review closed: a wash trade cannot reprice the pool within a block (stored, rate-limited mark), deposits and redeems carry slippage floors, the performance fee is pool-level leader shares that no redeem can dodge or reset, inventory sales are price-banded and sized to the queue, members can always exit after a leader replacement, dead queue slots cannot brick settlement, locked quote can be freed by anyone, redeems are strictly FIFO: `test/unit/StrategyPoolAdversarial.t.sol` and the extended `test/invariants/StrategyPool*`.

## Closed in this round (were conditions before)

- **Monitoring:** OpenTelemetry gauges and counters in the service (indexer lag and poll age, vault solvency per token, pool NAV per share and queued shares, dropped chat facts), Prometheus rules in `deploy/monitoring/alerts.yml`, exporter wiring in `deploy/monitoring/README.md`.
- **BSR publication:** `buf-push` job in CI runs on `v*` tags when `BUF_TOKEN` is set; maintainers' steps in `docs/ONBOARDING.md`.
- **Mobile signing:** WalletConnect (Reown AppKit 1.9.0) in both the chat app and the terminal behind `WALLETCONNECT_PROJECT_ID`, with chain switching and `personal_sign` for wallet links; read-only fallback without a project id.
- **Independent contract review:** performed and every finding fixed with regression tests (see above).
- **Supply chain:** shared Makefile pinned by commit and checksum; every GitHub Action pinned to a commit SHA; read-only workflow token.
- **Android build of the terminal:** found broken on first APK build (a reown_appkit transitive plugin declares compileSdk 31 and a missing ProGuard file); fixed in the root Gradle file. The same run found and fixed an unbounded WalletConnect initialisation spinner and a header drawn under the status bar; each has a regression test.

## External prerequisites before mainnet or real funds

Nothing is open in either repository. These need parties or credentials outside the code:

1. An external audit engagement for `AssetVault`, `OrderBook`, `StrategyPool`, `PoolFactory`, `FeeRouter`, `MarketFactory`, `MarketRegistry` (the internal adversarial review is not a substitute).
2. Canonical USDC and wS addresses on Sonic mainnet and a multisig to propose on the timelock; deploy with `DEPLOY_MOCKS=false`, `USE_TIMELOCK=true`, conservative `TVL_CAP_*`.
3. Secrets and ids per environment: `BUF_TOKEN` (first BSR push), `WALLETCONNECT_PROJECT_ID`, `POOL_CREATOR_KEY_FILE`, Keto grants for the service principal.
4. A running Prometheus/Alertmanager (or OTLP collector) to load `deploy/monitoring/alerts.yml` into, and an on-call route.
5. Legal and geo copy on the marketing site and in the apps.

## How to re-run this verification

```bash
git clone --recurse-submodules <repo> /tmp/socialtrader && cd /tmp/socialtrader
export PATH="$HOME/.foundry/bin:$PATH"
make ci && bash scripts/e2e-revenue.sh
```
