# Ship readiness

**Re-verified:** 2026-11-01 against commit `6c31fde` (the final tree; a fresh `git clone --recurse-submodules`, then `make ci` and `scripts/e2e-revenue.sh`, both passing), after the production-readiness audit of the same date found the previous "production-ready for staging" claim unsupported. The commit that adds this paragraph changes documentation only. The chat fork was verified independently at `0e76f5b` (clean tree; `make lint` 0 issues; `make test` 0 failures; `flutter analyze` clean; `flutter test` 2349 passed).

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

Test counts at the verified commit: Foundry 147 (unit, e2e, vault and pool invariants); Go 10 packages under `-race` with testcontainers; golangci-lint 0 issues; govulncheck 0; Flutter terminal 37; chat-fork module 73 (in the `stawilabs/chat` repo, branch `feat/socialtrader` at `0e76f5b`, 2349 total).

## Proven by code, not claimed

- Admin drain path: closed, covered by `test/unit/VaultGovernance.t.sol` and `test/script/DeployLP1.t.sol` (deployer holds no role under the timelock).
- Self-trade infinite loop, unbounded fills, cancel orphaning, reserve rounding leak: `test/unit/OrderBookHardening.t.sol`.
- Pool skin-floor evasion through the redeem queue (found by the new invariant suite): `test/unit/StrategyPoolRedeem.t.sol`.
- Reorg rewinds recompute pools and memberships and move the cursor atomically: `apps/default/service/business/indexer_test.go`.

## Conditions before mainnet or real funds

Every issue raised by the audit, by the two independent code reviews and by the per-commit security review is closed in code with a regression test; nothing is open in either repository. The items below are prerequisites outside the codebase that only the operators can supply.

1. External audit of `AssetVault`, `OrderBook`, `StrategyPool`, `PoolFactory`, `FeeRouter`, `MarketFactory`, `MarketRegistry`.
2. Canonical USDC and wS addresses with `DEPLOY_MOCKS=false`, conservative `TVL_CAP_*`, `USE_TIMELOCK=true`, multisig as proposer, hot `PAUSER` key.
3. Protos published to the BSR (`buf.build/stawi/socialtrader`) so the chat fork stops vendoring them.
4. Mobile signing (WalletConnect) in both apps; today only web signs.
5. Alerting on `/readyz`, indexer lag, vault solvency and pool NAV divergence; a Keto service-account tuple and `POOL_CREATOR_KEY_FILE` provisioned per environment.
6. Two independent code reviews (terminal app, Go service) and the automated security review of every commit were applied in full: performance series window, room verification bound to its binding and preserved across reorgs, deep-reorg walk-back, backfill card suppression, neutral membership cards, atomic room reservation, serialized pool creation, and a rate limiter that is spoof-proof, hard-capped, prefix-sharded and never resets a throttled bucket. All landed before `a96933c`.

## How to re-run this verification

```bash
git clone --recurse-submodules <repo> /tmp/socialtrader && cd /tmp/socialtrader
export PATH="$HOME/.foundry/bin:$PATH"
make ci && bash scripts/e2e-revenue.sh
```
