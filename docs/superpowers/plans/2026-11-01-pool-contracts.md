# Pool Contracts Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship `StrategyPool` and `PoolFactory` so a group's members hold shares of one pool that the leader trades on the existing on-chain order book, with deposits, queued redeems, a high-water-mark performance fee, and a keyless production deploy.

**Architecture:** The pool contract is itself the trader: it deposits members' quote into `AssetVault` under its own address and calls `OrderBook` directly, so no new vault roles exist and gas is independent of member count. Shares are ERC-4626-shaped over a NAV computed from the pool's vault buckets plus base inventory marked at the book's last trade price with a 50 bps haircut. `PoolFactory` deploys pools behind `FEATURE_STRATEGY_POOL`.

**Tech Stack:** Solidity 0.8.28, Foundry 1.7, OpenZeppelin 5.2.0 (`ERC20Permit`, `AccessControl`, `ReentrancyGuard`, `SafeERC20`).

**Spec:** `docs/superpowers/specs/2026-11-01-group-pool-trading-design.md` §5

## Global Constraints

- `MARK_BOUND_BPS = 50`; `MAX_PERFORMANCE_FEE_BPS = 2000`; NAV per share scaled by `1e18`; first deposit mints shares 1:1 with quote units.
- `FEATURE_STRATEGY_POOL = keccak256("FEATURE_STRATEGY_POOL")` already exists in `FeatureGate.sol`; pools and the factory must revert `FeatureDisabled()` when it is off.
- No key may hold `OPERATOR_ADMIN_ROLE`; pool admin is the governance address (`DeployLP1.governance`), never the deployer in timelock mode.
- Every new external function has a Foundry test that failed before the implementation. `forge fmt --check` clean. Existing 89 tests stay green.
- Commit after each task with the session trailer `Claude-Session: https://claude.ai/code/session_012SsyahWTdC9HqJr4rmKxPX`.

## Review Focus

1. A member whose queued redeem is never settled by the leader: after `REDEEM_GRACE = 24 hours` anyone may call `sellInventoryForRedeems`, so funds cannot be held hostage (Task 5 test `test_queue_anyoneCanSellInventoryAfterGrace`).
2. Deposit while the pool holds base inventory and the book has never traded: `nav()` reverts `NoMark()`, so a deposit cannot be mispriced at zero inventory value (Task 2 test `test_nav_revertsNoMarkWithInventory`).
3. Leader redeeming below the skin floor while members remain: reverts `LeaderSkinTooLow()` (Task 4 test `test_redeem_leaderCannotDropBelowSkin`).
4. Rounding: shares minted for a tiny deposit against a large NAV can be zero; `deposit` must revert `ZeroShares()` rather than take assets for nothing (Task 2 test `test_deposit_revertsZeroShares`).
5. Fee token flow: the performance fee goes to the leader wallet as ERC20, never credited to pool shares, so NAV per share is unchanged after a redeem (Task 4 test `test_redeem_navPerShareUnchangedAfterFee`).

---

## File Structure

- Create `contracts/src/pool/StrategyPool.sol`: shares, NAV, deposit, redeem + queue, performance fee, leader trading, admin controls. One contract, about 400 lines.
- Create `contracts/src/pool/PoolFactory.sol`: `POOL_CREATOR_ROLE`, `createPool`, registry of pools, pool admin address.
- Create `contracts/src/interfaces/IStrategyPool.sol`: external surface used by the Go indexer and the factory (events and functions).
- Modify `contracts/src/mocks/MockERC20.sol`: inherit `ERC20Permit`.
- Modify `contracts/script/DeployLP1.s.sol`: deploy `PoolFactory`, grant `POOL_CREATOR_ROLE` from `POOL_CREATOR` env, enable `FEATURE_STRATEGY_POOL` only when `DEPLOY_MOCKS=true`, hand roles to timelock.
- Create `contracts/test/unit/StrategyPool.t.sol`, `contracts/test/unit/StrategyPoolRedeem.t.sol`, `contracts/test/unit/PoolFactory.t.sol`, `contracts/test/invariants/StrategyPoolHandler.sol`, `contracts/test/invariants/StrategyPool.invariants.t.sol`, `contracts/test/e2e/PoolE2E.t.sol`.
- Modify `contracts/test/script/DeployLP1.t.sol`: factory roles and feature flag per mode.

### Shared test fixture

Each pool test file reuses one fixture (copy into each file, Foundry has no shared base here): deploy `FeatureGate`, `AssetVault`, `FeeRouter`, `MarketRegistry`, `MarketFactory`, `MockERC20 usdc(6)`, `MockERC20 wS(18)`; grant the vault `OPERATOR_ADMIN_ROLE` to the factory; `createMarket("S/USDC", keccak256("S_USDC"), wS, usdc, 1e16, 1e6, 32, 50_000, 5, 10, 0)`; enable `FEATURE_MATCHING` and `FEATURE_STRATEGY_POOL`; deploy `PoolFactory(admin, registry, vault, gate)`; grant `POOL_CREATOR_ROLE` to `admin`; `pool = StrategyPool(factory.createPool(MARKET, leader, 1000, 1000, 0, "room-1"))`. Fund `leader`, `alice`, `bob`, `mm` (market maker) with 1,000,000e6 USDC and 1,000e18 wS; `mm` deposits both into the vault directly so it can quote the book.

---

### Task 1: Interfaces, permit mock, pool skeleton that deploys

**Files:**
- Create: `contracts/src/interfaces/IStrategyPool.sol`
- Create: `contracts/src/pool/StrategyPool.sol`
- Create: `contracts/src/pool/PoolFactory.sol`
- Modify: `contracts/src/mocks/MockERC20.sol`
- Test: `contracts/test/unit/PoolFactory.t.sol`

**Interfaces:**
- Produces `IStrategyPool`:
  ```solidity
  event Deposited(address indexed receiver, address indexed payer, uint256 assets, uint256 shares, uint256 navPerShare);
  event Redeemed(address indexed owner, address indexed receiver, uint256 shares, uint256 assets, uint256 fee, uint256 navPerShare);
  event RedeemQueued(address indexed owner, uint256 shares, uint256 index);
  event RedeemCancelled(address indexed owner, uint256 index);
  event LeaderOrder(uint64 orderId, bool isBid, uint128 price, uint128 baseAmount, bool ioc);
  event PerformanceFeePaid(address indexed leader, uint256 amount, uint256 newHwmNavPerShare);
  event PausedSet(bool paused); event LeaderReplaced(address indexed oldLeader, address indexed newLeader);
  event MaxTvlSet(uint256 maxTvlQuote); event PerformanceFeeSet(uint16 bps);
  function deposit(uint256 assets, address receiver) external returns (uint256 shares);
  function depositWithPermit(uint256 assets, address receiver, uint256 deadline, uint8 v, bytes32 r, bytes32 s) external returns (uint256 shares);
  function redeem(uint256 shares, address receiver) external returns (uint256 assets);
  function settleQueue(uint256 maxItems) external returns (uint256 settled);
  function cancelQueued(uint256 index) external;
  function nav() external view returns (uint256);
  function navPerShare() external view returns (uint256);
  function previewDeposit(uint256 assets) external view returns (uint256 shares);
  function previewRedeem(uint256 shares) external view returns (uint256 assets, uint256 fee);
  function queuedRedeemTotalShares() external view returns (uint256);
  ```
- Produces `PoolFactory`: `bytes32 POOL_CREATOR_ROLE = keccak256("POOL_CREATOR_ROLE")`; `function createPool(bytes32 marketId, address leader, uint16 performanceFeeBps, uint16 minLeaderSkinBps, uint256 maxTvlQuote, string calldata roomRef) external returns (address pool)`; `event PoolCreated(address indexed pool, bytes32 indexed marketId, address indexed leader, string roomRef)`; `address[] public pools`; `mapping(bytes32 => address) public poolByRoomRef` (key `keccak256(bytes(roomRef))`); `mapping(address => bool) public isPool`; `address public poolAdmin`; `function setPoolAdmin(address) onlyRole(DEFAULT_ADMIN_ROLE)`; errors `FeatureDisabled()`, `MarketUnknown()`, `RoomRefTaken()`, `FeeTooHigh()`, `ZeroAddress()`.
- Produces `StrategyPool` constructor: `(address admin, address leader, MarketRegistry registry, AssetVault vault, IFeatureGate gate, bytes32 marketId, uint16 performanceFeeBps, uint16 minLeaderSkinBps, uint256 maxTvlQuote)`; immutables `book`, `base`, `quote` read from the registry.

- [ ] **Step 1: Write failing factory tests** in `test/unit/PoolFactory.t.sol` using the shared fixture:
  - `test_createPool_deploysAndRegisters`: `isPool(pool)`, `pools(0) == pool`, `poolByRoomRef(keccak256("room-1")) == pool`, `pool.leader() == leader`, `pool.book() == registry.getMarket(MARKET).orderBook`, event `PoolCreated` emitted.
  - `test_createPool_revertsWithoutRole`: `alice` → `AccessControlUnauthorizedAccount`.
  - `test_createPool_revertsWhenFeatureOff`: gate off → `FeatureDisabled()`.
  - `test_createPool_revertsUnknownMarket`: `keccak256("NOPE")` → `MarketUnknown()`.
  - `test_createPool_revertsDuplicateRoomRef` → `RoomRefTaken()`.
  - `test_createPool_revertsFeeAboveCap`: 2001 bps → `FeeTooHigh()`.
  - `test_mock_supportsPermit`: `usdc.nonces(alice) == 0` and `usdc.DOMAIN_SEPARATOR() != 0`.
- [ ] **Step 2: Run** `forge test --match-contract PoolFactoryTest`. Expected: compilation failure on missing contracts.
- [ ] **Step 3: Implement** `MockERC20 is ERC20, ERC20Permit` (constructor passes `name_` to `ERC20Permit`); `IStrategyPool`; `PoolFactory` (AccessControl; constructor `(address admin, MarketRegistry registry, AssetVault vault, IFeatureGate gate)` grants `DEFAULT_ADMIN_ROLE` to admin and sets `poolAdmin = admin`); `StrategyPool` with constructor, immutables, storage, events, errors and view stubs that compile (`nav` returns quote buckets only for now; deposit/redeem bodies land in Tasks 2–5).
- [ ] **Step 4: Run** `forge test --match-contract PoolFactoryTest -vv`. Expected: 7 PASS. Then `forge test`: 89 prior tests still PASS.
- [ ] **Step 5: Commit** `feat(pool): PoolFactory, IStrategyPool, StrategyPool skeleton, permit on MockERC20`.

### Task 2: NAV and deposits

**Files:**
- Modify: `contracts/src/pool/StrategyPool.sol`
- Test: `contracts/test/unit/StrategyPool.t.sol`

**Interfaces:**
- Produces internal `_nav() returns (uint256 navQuote, uint256 quoteTotal, uint256 baseTotal)`; `navPerShare() = totalShares == 0 ? 1e18 : nav() * 1e18 / totalShares`; `previewDeposit(assets) = totalShares == 0 ? assets : assets * totalShares / nav()`.
- Errors: `ZeroAmount()`, `ZeroAddress()`, `ZeroShares()`, `Paused()`, `FeatureDisabled()`, `NoMark()`, `TvlCapExceeded()`, `LeaderSkinTooLow()`.

- [ ] **Step 1: Write failing tests**:
  - `test_deposit_firstMintsOneToOne`: leader deposits 1_000e6 → `shares(leader) == 1_000e6`, `totalShares == 1_000e6`, `nav() == 1_000e6`, vault `balanceOf(pool, usdc).free == 1_000e6`, `Deposited` emitted with `navPerShare == 1e18`.
  - `test_deposit_secondMintsProRata`: leader 1_000e6, then `mm` quotes an ask and the leader buys 100e18 wS at 2e6 (price moves inventory into base), `mm` lifts so `lastTradePrice = 2e6`; alice deposits 500e6 → `shares(alice) == previewDeposit(500e6)` and `shares(alice) * nav() / totalShares` within 1 unit of 500e6.
  - `test_deposit_withPermit_singleApproval`: alice signs EIP-2612 permit (`vm.sign`) for the pool; `depositWithPermit` succeeds with no prior `approve`.
  - `test_deposit_revertsZeroShares`: after NAV grows to 1e12 per 1 share (seed with mint), depositing 1 unit → `ZeroShares()`.
  - `test_deposit_revertsWhenPaused`, `test_deposit_revertsWhenFeatureOff`, `test_deposit_revertsOverTvlCap` (create pool with `maxTvlQuote = 1_500e6`; 1_000e6 + 600e6 → `TvlCapExceeded()`).
  - `test_deposit_memberBeforeLeaderRevertsSkin`: alice deposits first with `minLeaderSkinBps = 1000` → `LeaderSkinTooLow()`; after leader deposits 1_000e6, alice may deposit up to 9_000e6 and 9_001e6 reverts.
  - `test_nav_marksInventoryWithHaircut`: pool holds 100e18 wS and 0 quote, `lastTradePrice = 2e6` → `nav() == 100 * 2e6 * 9950 / 10000`.
  - `test_nav_revertsNoMarkWithInventory`: fresh market with no trades, pool holds base (transfer via leader placing and `mm` filling is impossible without a trade, so use a second market whose book never traded: create market `S2_USDC`, pool on it, and `vm.store` is not allowed; instead deposit quote, have leader `placeLimit` bid and `mm` sell into it; then `vm.prank(admin); registry.setMarketActive(...)` is irrelevant). Simplest faithful setup: deploy pool on a market, deposit quote, leader buys base from `mm` so `lastTradePrice != 0`; then assert `nav()` works; the NoMark path is reached by a pool whose base arrives before any trade, which cannot happen through the pool itself. Therefore assert the guard via `test_nav_zeroInventoryNeedsNoMark` (no base, mark 0, `nav()` returns quote) and `test_nav_revertsNoMarkWithInventory` using a `MockBookNoMark` harness? Avoid harness: use `vm.mockCall(address(book), abi.encodeWithSelector(OrderBook.lastTradePrice.selector), abi.encode(uint128(0)))` after inventory exists → expect `NoMark()`.
- [ ] **Step 2: Run** `forge test --match-contract StrategyPoolTest`. Expected: FAIL (reverts / zero values).
- [ ] **Step 3: Implement** `_nav`, `nav`, `navPerShare`, `previewDeposit`, `deposit`, `depositWithPermit` (`IERC20Permit(quote).permit` in `try/catch` so a front-run permit still lets `deposit` proceed), `_checkLeaderSkin()`, `_requireLive()` (feature on, not paused). Deposit path: `safeTransferFrom` → `forceApprove(vault)` → `vault.deposit(quote, assets)`; set `hwmNavPerShare = 1e18` on first deposit.
- [ ] **Step 4: Run** `forge test --match-contract StrategyPoolTest -vv`. Expected: all PASS.
- [ ] **Step 5: Commit** `feat(pool): NAV with marked inventory and share-minting deposits`.

### Task 3: Leader trading through the pool

**Files:**
- Modify: `contracts/src/pool/StrategyPool.sol`
- Test: `contracts/test/unit/StrategyPool.t.sol`

**Interfaces:**
- Produces leader-only: `placeLimit(bool isBid, uint128 price, uint128 baseAmount) returns (uint64)`, `placeLimitHinted(bool, uint128, uint128, uint128 hint) returns (uint64)`, `placeIoc(bool isBuy, uint128 limitPrice, uint128 baseAmount, uint8 maxLevels) returns (uint128 filledBase)`, `cancel(uint64 orderId)`, `claimToFree(address token, uint256 amount)`; modifier `onlyLeader` → `NotLeader()`; all revert `Paused()` when paused.

- [ ] **Step 1: Write failing tests**: `test_leader_placeLimitRestsAsPool` (order `trader == address(pool)` via `book.getOrder`), `test_leader_iocBuysInventory` (pool base free increases, `LeaderOrder` emitted with `ioc == true`), `test_leader_cancelReleasesPoolReserve`, `test_leader_claimToFreeMovesMakerProceeds`, `test_nonLeaderCannotTrade` (`NotLeader()`), `test_tradingBlockedWhenPaused`.
- [ ] **Step 2: Run** → FAIL (functions missing).
- [ ] **Step 3: Implement** the five functions as thin forwards to `book` / `vault` with events.
- [ ] **Step 4: Run** → PASS; full suite PASS.
- [ ] **Step 5: Commit** `feat(pool): leader trades pool inventory on the order book`.

### Task 4: Redeem with performance fee on high-water mark

**Files:**
- Modify: `contracts/src/pool/StrategyPool.sol`
- Test: `contracts/test/unit/StrategyPoolRedeem.t.sol`

**Interfaces:**
- Produces `redeem(shares, receiver) returns (uint256 assets)`: `assets == 0` means queued; `previewRedeem(shares) returns (assets, fee)` where `gross = shares * nav / totalShares`, `fee = navPerShare > hwm ? (navPerShare - hwm) * shares / 1e18 * performanceFeeBps / 1e4 : 0`, `assets = gross - fee`. Errors `InsufficientShares()`.

- [ ] **Step 1: Write failing tests**:
  - `test_redeem_paysProRataFromFreeQuote`: leader 1_000e6, alice 1_000e6, alice redeems 500e6 shares → receives 500e6 USDC, `totalShares == 1_500e6`, `Redeemed` emitted with `fee == 0`.
  - `test_redeem_chargesFeeAboveHwm`: after a profitable round trip (leader buys 100e18 at 2e6 from `mm`, `mm` bids 2.2e6, leader sells) nav grows ~10%; alice redeems all; `fee == (navPerShare - 1e18) * shares / 1e18 * 1000 / 1e4`; leader USDC wallet balance increased by `fee`; `hwmNavPerShare == navPerShare` after.
  - `test_redeem_noFeeBelowHwm`: after a losing trade, `fee == 0` and hwm unchanged.
  - `test_redeem_navPerShareUnchangedAfterFee`: `navPerShare()` before and after a fee-paying redeem differ by at most 1.
  - `test_redeem_leaderCannotDropBelowSkin`: with alice in the pool, leader redeeming to below 10% → `LeaderSkinTooLow()`; after alice exits fully, leader can redeem everything.
  - `test_redeem_revertsInsufficientShares`.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Implement** `previewRedeem`, `redeem` (burn, `vault.withdraw(quote, gross)`, `safeTransfer(receiver, assets)`, `safeTransfer(leader, fee)`, raise hwm, skin check). Queue branch lands in Task 5; for now revert `InsufficientLiquidity()` when free quote < gross.
- [ ] **Step 4: Run** → PASS; full suite PASS.
- [ ] **Step 5: Commit** `feat(pool): redeem with pool-level high-water-mark performance fee`.

### Task 5: Redeem queue and inventory sale

**Files:**
- Modify: `contracts/src/pool/StrategyPool.sol`
- Test: `contracts/test/unit/StrategyPoolRedeem.t.sol`

**Interfaces:**
- Produces `struct QueuedRedeem { address owner; uint256 shares; uint64 requestedAt; }`, `queue(uint256) view`, `queueHead() view`, `settleQueue(uint256 maxItems) returns (uint256)`, `cancelQueued(uint256 index)`, `sellInventoryForRedeems(uint128 baseAmount, uint128 limitPrice, uint8 maxLevels) returns (uint128 filled)`, `REDEEM_GRACE = 24 hours`; errors `NotQueueOwner()`, `NothingQueued()`, `TooEarly()`.

- [ ] **Step 1: Write failing tests**:
  - `test_redeem_queuesWhenQuoteIlliquid`: leader deposits 1_000e6 and buys 450e18 wS at 2e6 (900e6 spent); alice (who deposited 1_000e6 before the buy) redeems 1_000e6 shares → returns 0, `RedeemQueued(alice, 1_000e6, 0)`, `queuedRedeemTotalShares() == 1_000e6`, alice's `shares` unchanged.
  - `test_settleQueue_paysInOrderAsLiquidityArrives`: leader `sellInventoryForRedeems` into `mm` bid → `settleQueue(10)` pays alice, `queueHead() == 1`, event `Redeemed`.
  - `test_settleQueue_stopsAtFirstUnaffordable`: two queued, liquidity for one → returns 1.
  - `test_cancelQueued_restoresFreedom`: alice cancels → `queuedRedeemTotalShares() == 0`, can `redeem` later; cancelling someone else's → `NotQueueOwner()`.
  - `test_queue_anyoneCanSellInventoryAfterGrace`: bob calls `sellInventoryForRedeems` → `NotLeader()`; `vm.warp(+24h+1)` → succeeds; with empty queue → `NothingQueued()`.
  - `test_queuedSharesCannotBeRedeemedTwice`: alice queues 1_000e6 then `redeem(1)` → `InsufficientShares()`.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Implement**: queue array + head, `queuedShares[owner]`, `redeem` enqueues instead of reverting when `freeQuote < gross`; `settleQueue` walks from head paying with the same fee logic; `cancelQueued` tombstones (`shares = 0`); `sellInventoryForRedeems` callable by leader always, by anyone once `queue[queueHead].requestedAt + REDEEM_GRACE <= block.timestamp`.
- [ ] **Step 4: Run** → PASS; full suite PASS.
- [ ] **Step 5: Commit** `feat(pool): redeem queue with permissionless inventory sale after grace`.

### Task 6: Admin controls

**Files:**
- Modify: `contracts/src/pool/StrategyPool.sol`
- Test: `contracts/test/unit/StrategyPool.t.sol`

**Interfaces:**
- Produces `onlyAdmin` (`admin` immutable set from `PoolFactory.poolAdmin` at creation) → `NotAdmin()`; `setPaused(bool)`, `setMaxTvlQuote(uint256)`, `setPerformanceFeeBps(uint16)` (reverts `FeeTooHigh()` if above current once `totalShares > 0`), `replaceLeader(address)` (reverts `NotPaused()` unless paused; emits `LeaderReplaced`).

- [ ] **Step 1: Write failing tests** for each function's happy path and each revert, plus `test_replaceLeader_newLeaderCanTradeAfterUnpause`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** → PASS. **Step 5: Commit** `feat(pool): admin pause, caps, fee lowering, leader replacement`.

### Task 7: Invariants and end-to-end pool flow

**Files:**
- Create: `contracts/test/invariants/StrategyPoolHandler.sol`, `contracts/test/invariants/StrategyPool.invariants.t.sol`, `contracts/test/e2e/PoolE2E.t.sol`

- [ ] **Step 1: Write handler** with actions `deposit(actorSeed, amount)`, `redeem(actorSeed, shareSeed)`, `settleQueue()`, `leaderBuy(amount)`, `leaderSell(amount)` (against `mm` resting orders refreshed each call), `cancelQueued(actorSeed)`; ghost `totalDeposited`, `totalPaidOut`, `totalFees`.
- [ ] **Step 2: Write invariants**: `invariant_sharesSumEqualsTotal`, `invariant_poolNeverPaysMoreThanNav` (`totalPaidOut + totalFees <= totalDeposited + realizedGainsUpperBound` where upper bound is `mm`'s cumulative loss), `invariant_leaderSkinHoldsWhenMembersPresent`, `invariant_vaultSolvencyHolds` (reuse the vault check).
- [ ] **Step 3: Write e2e** `test_e2e_joinTradeRedeem`: leader deposits → alice and bob deposit with permit → leader buys from `mm` → `mm` bids higher → leader sells → alice redeems with fee → bob queues (illiquid) → `sellInventoryForRedeems` → `settleQueue` → protocol fees accrued in vault > 0 and treasury can withdraw.
- [ ] **Step 4: Run** `forge test --match-path 'test/invariants/StrategyPool*'` and the e2e. Expected: PASS with `runs: 64, calls: 2048, reverts: 0` (handlers wrap calls in `try/catch`).
- [ ] **Step 5: Commit** `test(pool): invariants and end-to-end join/trade/redeem flow`.

### Task 8: Deploy script and role matrix

**Files:**
- Modify: `contracts/script/DeployLP1.s.sol`, `contracts/test/script/DeployLP1.t.sol`

**Interfaces:**
- Produces `PoolFactory public poolFactory` on `DeployLP1`; env `POOL_CREATOR` (optional address granted `POOL_CREATOR_ROLE`); `FEATURE_STRATEGY_POOL` enabled only when `DEPLOY_MOCKS=true`.

- [ ] **Step 1: Write failing tests**: `test_timelock_poolFactoryGovernedByTimelock` (factory `DEFAULT_ADMIN_ROLE` held by timelock, not deployer; `poolAdmin == governance`), `test_poolCreatorFromEnv` (`vm.setEnv("POOL_CREATOR", ...)` → role granted), `test_strategyPoolFeatureOffInProduction` (`DEPLOY_MOCKS=false` path with `USDC`/`WS` env set to mock addresses deployed in the test → `gate.enabled(FEATURE_STRATEGY_POOL) == false`), `test_local_strategyPoolFeatureOn`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement** in `run()` and `_handOverToTimelock()` (grant/renounce factory roles; `poolFactory.setPoolAdmin(governance)` before renouncing). **Step 4: Run** full suite → PASS. **Step 5: Commit** `feat(deploy): PoolFactory in LP-1 deploy, keyless under timelock`.

### Task 9: Docs

**Files:**
- Modify: `docs/ARCHITECTURE.md` (pool in system context), `docs/GOVERNANCE_AND_OPS.md` (roles table: `OPERATOR_ADMIN_ROLE`, `POOL_CREATOR_ROLE`, pool admin; `forceRelease` runbook line), `docs/REVENUE.md` (performance fee), `docs/SHIP_READY.md` (replace the stale verdict with a pointer to the audit and this plan's status).
- [ ] **Step 1: Edit the four docs.** **Step 2: `make website-sync-docs` succeeds.** **Step 3: Commit** `docs: pools, roles, fees after audit hardening`.
