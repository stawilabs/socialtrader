# Terminal App and Release Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn `apps/socialtrader` into the leader's trading terminal and public pool browser against the new Connect API, remove every dishonest "verified" surface, then merge all branches, run CI from a clean clone and re-issue the audit verdict.

**Architecture:** The app keeps Provider + ChangeNotifier (small app, no reason to migrate) but talks Connect-JSON (`POST /<package>.<Service>/<Method>` with JSON bodies) through a thin `SocialTraderApi` interface that tests fake. Screens: Groups (pools) → Pool detail (performance, members, join/redeem, leader panel) → Trade (book + leader order entry when a pool is selected, direct trading otherwise) → Portfolio.

**Tech Stack:** Flutter stable (Dart ^3.12), `http`, `provider`, `flutter_test`.

**Spec:** `docs/superpowers/specs/2026-11-01-group-pool-trading-design.md` §7.3, §10

## Global Constraints

- Every screen has widget tests for loading, empty, error and ready states with a fake API; `flutter analyze` clean; `flutter test` green before each commit.
- A green "verified" badge appears only when `tier == "finalized"`; no fake preview content anywhere.
- Signing only via the connected wallet; mobile stays read-only until WalletConnect lands.
- Commit trailer `Claude-Session: https://claude.ai/code/session_012SsyahWTdC9HqJr4rmKxPX`.

## Review Focus

1. API returns Connect error JSON (`{"code":"invalid_argument","message":...}`): the UI must show the message, not "HTTP 400" (Task 1 `connectClient_surfacesConnectErrorMessage`).
2. Pool with zero shares and no NAV history must render "no history yet", not NaN return (Task 3 `poolScreen_handlesEmptySeries`).
3. Leader panel must be hidden when the connected wallet differs from `pool.leader` only by case (checksummed vs lowercase) → compare case-insensitively (Task 3 `poolScreen_leaderPanelCaseInsensitive`).
4. Join with amount 0 or non-numeric is blocked client-side (Task 3 `joinCard_rejectsBadAmount`).
5. Market dropdown when `ListMarkets` is empty: Trade tab shows an explanation, no crash (Task 4 `tradeScreen_noMarkets`).

---

### Task 1: Connect JSON client

**Files:** Modify `lib/core/api/api_client.dart`; Create `lib/core/api/socialtrader_api.dart` (abstract interface), `lib/core/api/models.dart` (`Market`, `Pool`, `Membership`, `NavPoint`, `PoolPerformance`, `BookSnapshot`, `PreparedTx`, `VaultBalance`, `AgentInfo`); Test `test/core/api/api_client_test.dart`.

**Interfaces:**
- `abstract class SocialTraderApi { Future<AgentInfo> agent(); Future<List<Market>> listMarkets(); Future<BookSnapshot> getBook(String marketId); Future<List<Pool>> listPools(); Future<Pool> getPool(String address); Future<Membership> getMembership(String pool, String wallet); Future<PoolPerformance> getPoolPerformance(String pool); Future<PreparedTx> preparePoolDeposit({required String pool, required String assets, required String receiver}); Future<PreparedTx> preparePoolRedeem({required String pool, required String shares, required String receiver}); Future<PreparedTx> prepareLeaderOrder(LeaderOrderRequest r); Future<PreparedTx> prepareTx(String intent, Map<String,String> params); Future<Map<String,VaultBalance>> getPortfolio(String wallet); }`
- `ApiClient implements SocialTraderApi` posting to `'$baseUrl/socialtrader.v1.$service/$method'` with header `Content-Type: application/json`, decoding Connect error bodies into `ApiException(message, code: body['code'])`. `agent()` is `GET $baseUrl/v1/agent`.

- [ ] **Step 1:** Failing tests with `http.testing.MockClient`: `connectClient_postsJsonToProcedurePath` (asserts URL `/socialtrader.v1.PoolService/ListPools` and body `{}`), `connectClient_surfacesConnectErrorMessage`, `connectClient_parsesPoolPerformance` (return_bps/tier/series), `connectClient_agentUsesGet`.
- [ ] **Step 2:** `flutter test test/core/api` → FAIL. **Step 3:** Implement. **Step 4:** PASS. **Step 5:** Commit `feat(app): Connect JSON client for the socialtrader service`.

### Task 2: App state on the new API; honest top bar

**Files:** Modify `lib/features/app_state.dart`, `lib/features/shell/app_shell.dart`; Test `test/features/app_state_test.dart`, `test/features/shell_test.dart` with `FakeApi`.

**Interfaces:** `AppState` gains `pools`, `selectedPool`, `selectPool(address)`, `membership`, `performance`, `refreshPools()`, `refreshPool()`; `bootstrap()` loads `agent()` (chain id, version, markets) then pools; removes `hasOnChainVerification`, `status`, `flags` (replaced by `agent.chainId`, `agent.version`); `isTradingLive` = markets non-empty.

- [ ] **Step 1:** Failing tests: `appState_bootstrapLoadsAgentMarketsPools`, `appState_errorSurfacesAndRetries`, `shell_showsChainIdNoVerifiedIcon` (asserts no `Icons.verified` in the top bar).
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(app): app state over Connect API; remove unconditional verified badge`.

### Task 3: Groups and Pool screens

**Files:** Replace `lib/features/discover/discover_screen.dart` with `lib/features/groups/groups_screen.dart`; Create `lib/features/groups/pool_screen.dart`, `lib/widgets/pool_card.dart`, `lib/widgets/nav_sparkline.dart` (CustomPainter), `lib/features/groups/join_card.dart`, `lib/features/groups/leader_panel.dart`; Delete `lib/widgets/trader_card.dart`; Tests `test/features/groups/*.dart`.

**Interfaces:** `PoolCard(pool, performance?)` shows room ref/short address, NAV per share, return bps as `+x.xx%`, max drawdown, member count, tier badge (green only `finalized`, grey `indexed`); `PoolScreen(address)` sections: performance (sparkline + stats), my position (shares, %, value; Join card when zero and wallet connected; Redeem when > 0; explains queue), members table, recent fills, `LeaderPanel` when `wallet.address.toLowerCase() == pool.leader.toLowerCase()` with limit/IOC/cancel/claim/settle queue/sell for redeems through `prepareLeaderOrder`.

- [ ] **Step 1:** Failing tests: `groupsScreen_showsPoolsWithTierBadges`, `groupsScreen_emptyState`, `groupsScreen_errorState`, `poolScreen_handlesEmptySeries`, `poolScreen_joinCardWhenNoShares`, `poolScreen_redeemWhenShares`, `poolScreen_leaderPanelCaseInsensitive`, `poolScreen_leaderPanelHiddenForMember`, `joinCard_rejectsBadAmount`, `joinCard_requiresTapToSign`.
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(app): groups browser and pool detail with join, redeem and leader panel`.

### Task 4: Trade, Portfolio, Feed cleanup

**Files:** Modify `lib/features/trade/trade_screen.dart` (uses `prepareTx` via new API; hinted limit when book has levels; no-markets state), `lib/features/portfolio/portfolio_screen.dart` (faucet section only when `agent.network == "anvil"`; pool positions list), delete `lib/features/feed/feed_screen.dart` and its nav entry (fake preview cards removed; the social feed lives in the chat app); Tests `test/features/trade_screen_test.dart`, `test/features/portfolio_screen_test.dart`.

- [ ] **Step 1:** Failing tests: `tradeScreen_noMarkets`, `tradeScreen_submitsLimitWithHint`, `portfolio_faucetHiddenOffAnvil`, `portfolio_showsPoolPositions`, `shell_hasNoFeedTab`.
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(app): trade and portfolio on the new API; drop fake feed`.

### Task 5: Integration, CI from clean clone, audit re-verification

**Files:** Modify `.github/workflows/ci.yml` (jobs: contracts, go `apps/default` with Docker services for Postgres, flutter analyze+test for `apps/socialtrader`, e2e), `README.md` (new layout and run instructions), `docs/SHIP_READY.md` (replace with the re-run verification table and remaining conditions), `docs/API.md` (Connect procedures), `docs/ONBOARDING.md`.

- [ ] **Step 1:** Merge `feat/service` into `hardening/audit-fixes` (`git merge --no-ff`), resolve conflicts, `make ci`, `bash scripts/e2e-revenue.sh`.
- [ ] **Step 2:** Clean-clone check: `git clone --recurse-submodules <repo> /tmp/x && cd /tmp/x && make ci` (local path clone is fine).
- [ ] **Step 3:** Re-run the audit's structured verification (same ten sections) against the merged tree; each previously failing row must be PASS or carry a written mitigation; write the table into `docs/SHIP_READY.md` with date and commit hash.
- [ ] **Step 4:** Commit `docs: ship readiness re-verified after hardening and pools`; summarise what remains (external audit, mainnet tokens, WalletConnect, BSR push) as explicit conditions.
