# Group pool trading on the chat platform

**Date:** 2026-11-01
**Status:** approved for planning (user opted out of design questions; calls below are the author's and are marked)
**Supersedes:** the Mode B "custom allocation" framing in `docs/DESIGN.md` §11 for the first public release. Mode A (pooled) is the only path built.

## 1. Intent

A person who joins a trading group in the chat app should be auto-traded by that group with nothing more than a one-time commitment of funds. The group leader trades; every member shares the result in proportion to what they committed. Trading must stay non-custodial: the protocol never holds keys and no server can move member funds.

The chat application (`stawilabs/chat`, Go on Frame v3 + Flutter) is the member experience. SocialTrader supplies the on-chain exchange, the pool contracts, and a domain service that keeps chat rooms and pools in step. The pattern copied is the one `chat-loan-book` uses for the Stawi finance domain: domain code as functional options inside the chat fork, room metadata that opts a room into a domain, a durable `chat.room.event.published` fact for membership changes, payload types for domain cards, and a `features/<domain>` Flutter module with a fixed set of plug points.

### Why now

The 2026-11-01 audit found that the current product has no copy or pool mechanism at all, that its "verified performance" claim is unimplemented, and that the standalone Flutter app duplicates identity, profiles and messaging that the chat platform already provides. Building the member experience on chat removes that duplication and gives the trading product distribution inside an app people already open.

## 2. Goals, non-goals, anti-goals

**Goals**

- G1. Join a trading group room → commit an amount → shares in that group's pool. One wallet signature.
- G2. Leave the room → redeem. Redeem pays from free pool quote; otherwise it queues and the leader or anyone can settle it after inventory is sold.
- G3. The leader trades pool inventory through the existing on-chain order book as a single identity. Gas does not grow with member count.
- G4. Members see pool value, their share, fills and leader actions as cards in the room, in real time.
- G5. A pool's performance is derived only from on-chain NAV, deposit and redeem events, with the verification tiers the design already defines (`indexed` / `finalized`).
- G6. Every audit finding is closed, with a regression test, before any public network deploy.
- G7. The repo builds and tests from a clean clone in CI.

**Non-goals (this release)**

- Per-member risk caps, per-member stop-loss, or Mode B custom allocations.
- Multi-market pools. One pool trades one market.
- Fiat on-ramp, gas sponsorship, and native mobile wallets beyond WalletConnect.
- Perps, lending, leverage.
- Moving the chat app's own identity to wallets. Chat identity stays profile-based; a wallet is linked to a profile.

**Anti-goals (failure even if it works)**

- Any server-held key that can move member funds.
- A leader able to withdraw member funds to themselves other than through the performance fee.
- Showing a green "verified" badge from in-memory or unfinalized data.
- A member being auto-enrolled without an explicit signed commitment.

## 3. Constraints

- Chain: Sonic testnet (chain id 14601) first, same chain the Stawi app already targets; mainnet after external audit.
- Contracts: Solidity 0.8.28, Foundry, OpenZeppelin 5.2.0, existing `AssetVault` / `OrderBook` / `FeeRouter` / `MarketFactory` / `MarketRegistry` / `FeatureGate`.
- Go: Frame v3, Connect RPC, antinvestor `common` interceptors and `datastore` repositories, as the `golang-patterns` skill prescribes. The current `services/api` is a plain `net/http` service and will be reshaped, not patched.
- Chat fork: worktree `/home/j/code/stawilabs/chat-socialtrader`, branch `feat/socialtrader`, from `origin/main` at `c83e08f` (2026-10-20). Module path stays `github.com/stawilabs/chat`.
- Flutter: Riverpod 3 with code generation, go_router, Drift. Payload types 47+ are free in `proto/chat/v1/payload_type.proto`.
- Everything TDD. Contracts: Foundry unit + invariant. Go: table-driven with testcontainers for Postgres. Flutter: widget tests for every new screen state.

## 4. System shape

```
Chat app (Flutter)  ──Connect──►  chat default service (Go, Frame)  ──fact: chat.room.event.published──►  socialtrader service (Go, Frame)
      │                                   ▲                                                                       │
      │ wallet signs tx                   │ SendEvent as service principal (pool cards)                           │ indexes PoolCreated/Deposit/Redeem/
      ▼                                   └───────────────────────────────────────────────────────────────────────┘ NavSnapshot/OrderMatched; Postgres
Sonic: PoolFactory → StrategyPool ──(as trader)──► OrderBook ──► AssetVault
```

A **trading group** is: one chat room of type `group` whose metadata carries `socialtrader.pool_id = <pool address>`, plus one `StrategyPool` contract whose `leader` is the wallet linked to the room owner's profile.

## 5. On-chain design

### 5.1 StrategyPool (new, `contracts/src/pool/StrategyPool.sol`)

ERC-4626-shaped share accounting over the pool's own `AssetVault` balances. The pool contract is the trader: it calls `OrderBook.placeLimit / placeLimitHinted / placeIoc / cancel` and `AssetVault.claimToFree`, so its orders, reserves and fills are attributed to the pool address with no new vault roles.

State: `leader`, `marketId`, `book`, `vault`, `base`, `quote`, `totalShares`, `shares[account]`, `hwmNavPerShare`, `performanceFeeBps` (≤ 2000), `minLeaderSkinBps`, `maxTvlQuote`, `redeemQueue` (FIFO of `{account, shares}`), `paused`.

NAV in quote units: `free + reserved + claimable` of quote, plus base inventory (`free + reserved + claimable`) marked at `OrderBook.lastTradePrice` reduced by `MARK_BOUND_BPS` (50). If `lastTradePrice == 0` and base inventory is non-zero, deposits and redeems revert `NoMark`; the leader must trade first or hold only quote.

Functions:

- `deposit(uint256 assets, address receiver)`: pulls quote from `msg.sender`, deposits into the vault as the pool, mints `assets * totalShares / nav` shares (1:1 when empty). Enforces `maxTvlQuote`, `FEATURE_STRATEGY_POOL` on `FeatureGate`, and that the leader's skin stays above `minLeaderSkinBps` once anyone else has deposited. Emits `Deposited(receiver, assets, shares, navPerShareAfter)`.
- `depositWithPermit(...)`: same, with an EIP-2612 permit so joining is one signature plus one transaction. Falls back to plain `deposit` when the token lacks permit (mock USDC implements it).
- `redeem(uint256 shares, address receiver)`: burns shares; pays `shares * nav / totalShares` minus the performance fee from the pool's free quote via `vault.withdraw`. If free quote is insufficient it enqueues the request and emits `RedeemQueued`; `settleQueue(n)` is permissionless and pays queued requests in order as free quote becomes available. Members can `cancelQueued`.
- Performance fee: on every redeem, if `navPerShare > hwmNavPerShare`, the fee is `(navPerShare - hwm) * sharesRedeemed * performanceFeeBps / 1e4` in quote, paid to the leader's wallet, and the HWM is raised to the current NAV per share. No epochs, no O(members) loops.
- Leader-only trading: `placeLimit`, `placeLimitHinted`, `placeIoc`, `cancel`, `claimToFree`, `sellInventoryForRedeems(maxSlippageBps)` (IOC sell sized to the queued redeem total). Trading reverts while `paused` or when the pool's quote-equivalent exposure would breach `maxTvlQuote`.
- Governance (pool admin = PoolFactory owner/timelock): `setPaused`, `setMaxTvl`, `setPerformanceFeeBps` (lower only once live), `replaceLeader` (only when paused, for incident response).
- Views: `nav()`, `navPerShare()`, `previewDeposit`, `previewRedeem`, `queuedRedeems()`.

Invariants (Foundry): `sum(shares) == totalShares`; `nav()` never changes on deposit or redeem except by the exact amount moved and fee taken; a member can never redeem more quote than `shares * nav / totalShares`; leader fee ≤ `performanceFeeBps` of profit above HWM.

### 5.2 PoolFactory (new, `contracts/src/pool/PoolFactory.sol`)

`createPool(bytes32 marketId, address leader, uint16 performanceFeeBps, uint16 minLeaderSkinBps, uint256 maxTvlQuote, string roomRef)` by anyone holding `POOL_CREATOR_ROLE` (the socialtrader service principal) or governance. Looks up the market in `MarketRegistry`, deploys `StrategyPool`, emits `PoolCreated(pool, marketId, leader, roomRef)`. Gated by `FEATURE_STRATEGY_POOL`.

### 5.3 Existing contract changes (audit closure, done or in flight)

- OrderBook: bounded fills per transaction, terminating self-trade skip, O(1) cancel, exact reserve tracking, dust-cancel, pause guard, hinted insertion. Done.
- AssetVault: `OPERATOR_ADMIN_ROLE`, `forceRelease`, `reclassReservedToClaimable` removed. Done.
- DeployLP1: timelock path leaves the deployer powerless; test-covered. Done. Extend to deploy `PoolFactory` with `FEATURE_STRATEGY_POOL=false` and grant `POOL_CREATOR_ROLE` to the service principal address from env.
- MockERC20: add EIP-2612 permit (OpenZeppelin `ERC20Permit`).

## 6. Off-chain design: socialtrader service (this repo)

Reshaped from `services/api` into a Frame v3 service at `apps/default` with the `golang-patterns` layout: `handlers/` (Connect RPC), `business/`, `repository/` (datastore `BaseRepository`), `models/` (`data.BaseModel`), `events/`, `queues/`, `cmd/`.

### 6.1 Proto / API (`proto/socialtrader/v1`)

`PoolService`: `ListPools`, `GetPool`, `GetMembership(pool, wallet)`, `PreparePoolDeposit`, `PreparePoolRedeem`, `PrepareLeaderOrder`, `GetPoolPerformance` (NAV series with `as_of_block`, `tier`, `formula_version`). `MarketService`: `ListMarkets`, `GetBook`. `TradingService`: the existing prepare intents and portfolio. `LinkService`: `LinkWallet(profile, wallet, siwe_signature)`, `GetLinkedWallet`. All behind antinvestor auth interceptors; prepare endpoints also accept anonymous calls because the wallet signature is the authority, as today.

The agent JSON surface (`/v1/agent*`) is kept as a Connect-to-JSON compatible façade generated from the same protos; the hand-rolled OpenAPI fragment is removed. `make openapi-validate` validates the generated spec rather than checking the file exists.

### 6.2 Chat link (`business/chatlink.go`, `queues/chat_facts.go`)

Subscribes (Frame `WithRegisterSubscriber`) to `chat.room.event.published`. For facts whose `group_id` resolves to a known pool:

- `MEMBER_ADDED`: look up the member's linked wallet; if none, post a `POOL_JOIN_PROMPT` card asking them to link a wallet and commit; if present but no shares, post `POOL_JOIN_PROMPT` with the member's default commitment pre-filled. Idempotent on `event_id`.
- `MEMBER_REMOVED`: if the wallet holds shares, post a `POOL_LEAVE_PROMPT` card with a prepared redeem.
- `ROLE_CHANGED` to or from owner: post a notice; leader replacement on-chain stays a governance action.

Cards are posted with `ChatService.SendEvent` as the service principal (`servicecatalog.ServiceSocialTrader`, permission `socialtrader_card_post`). The indexer posts `POOL_FILL` and periodic `POOL_NAV` cards (at most one NAV card per pool per hour, and on every leader order).

### 6.3 Pool indexer (`business/pool_indexer.go`, Postgres)

Replaces the in-memory fill index. Tables: `pools`, `pool_memberships` (wallet, shares, cost basis), `pool_events` (raw decoded events, idempotent on `tx_hash:log_index`), `nav_snapshots` (per block with a pool event, plus hourly), `fills` (OrderMatched for all books), `wallet_links`. Reorg handling: rows carry `block_number` and `block_hash`; a poll that sees a different hash at a previously indexed height deletes rows from that height forward and re-indexes. `finalized` = height ≤ head − 10.

Leaderboard becomes two honest surfaces: **pool performance** (NAV return, max drawdown, age, member count) and **trader activity** (fill counts, volume) with no "verified" badge. Wash trading between a wallet's own pools is excluded by ignoring fills where maker and taker resolve to the same linked profile.

### 6.4 Profiles and auth

Profiles come from the antinvestor profile service through the existing `ProfilePort`; the memory store and the unauthenticated `POST /v1/profiles` are deleted. `LinkWallet` requires a SIWE signature over a server nonce bound to the profile id.

### 6.5 Operational closure

CORS allowlist enforced exactly. Rate limiter keyed on `RemoteAddr` unless `TRUSTED_PROXY_CIDRS` matches, with a bounded visitor map. Metrics via Frame's OpenTelemetry, labelled by Connect procedure. `readyz` requires DB, queue and RPC. Dockerfile with `setup` mode for migrations. go-ethereum ≥ 1.17, Go toolchain current. Pre-commit hook treats `*.sol` as source.

## 7. Chat fork design (`chat-socialtrader`)

### 7.1 Backend (`apps/default`)

- `service/socialtrader/` interface package: `Pools` (resolve pool for room, prepare deposit/redeem), `WalletLinks`; adapter over the socialtrader Connect client; `socialtradertest` fake.
- `service/business/socialtrader_rooms.go`: `WithSocialTrader(...)` option. On `CreateRoom`/`UpdateRoom` with `socialtrader.pool_id` metadata, validate the pool exists and the caller is its leader-linked profile. Persist metadata (the generic path already does on this branch).
- Fact publisher: generalise the `stawi.group_id` key lookup so a room opts in with either `stawi.group_id` or `socialtrader.pool_id`; `group_id` in the fact carries the pool address.
- Payload types 47–50: `POOL_JOIN_PROMPT`, `POOL_LEAVE_PROMPT`, `POOL_NAV`, `POOL_FILL`, each with a content message; `Room.socialtrader = 13` binding `{pool_id, market_id, leader_wallet, state}`.
- OPL permits: `socialtrader_card_post`, `socialtrader_room_bind`.

### 7.2 Flutter (`ui/lib/features/socialtrader`)

- `data/`: Connect clients for `PoolService`/`LinkService`; `wallet_service.dart` (injected provider on web, WalletConnect on mobile, address-paste read-only fallback); `commitment_settings.dart` (default commitment amount, stored per profile).
- `domain/`: pool binding from `room.hasSocialtrader()`, payload codec for types 47–50.
- `ui/`: `PoolHeaderChip` in the room app bar (NAV, my share); `JoinPoolSheet` (amount pre-filled from settings, "Commit" → sign → done); `LeavePoolSheet`; `PoolTab` in `room_detail_panel.dart` (value, members' share %, fills, leader orders, queued redeems); `PoolCardBubble` for the four payload types; `LeaderTradeSheet` (visible to the leader only: limit/IOC with price hint from the book, cancel, settle queue, sell for redeems); `/settings/trading` for wallet link and default commitment.
- Plug points edited: `router.dart`, `chat_screen.dart` (header action + banner), `virtualized_message_list.dart`, `room_detail_panel.dart`, `room_event.dart`, `chat_event_codec.dart`, `forward_sheet.dart`, `message_reply_preview.dart`, `notification_content_formatter.dart`.
- Join flow: invite accepted → room opens → `JoinPoolSheet` appears once (dismissible; the `POOL_JOIN_PROMPT` card remains) → tap Commit → wallet signs permit + deposit → card updates to "You hold x% of the pool".

### 7.3 Standalone app (`apps/socialtrader` in this repo)

Kept as the leader's trading terminal and public web view: pool list, pool page, book, leader order entry. Discover screen switches to pool performance. Its wallet code is shared conceptually, not by package, with the chat module.

## 8. Decisions made (author's calls, open to override)

1. Mode A only. Mode B is not built.
2. Pools are permissionless on-chain; room membership is the UX gate, enforced by the service and the app, not the contract. Reason: on-chain allowlists would make every join a leader transaction.
3. Commitment requires a signature every time. No auto-enrolment without signing (anti-goal). "Default commitment" only pre-fills the amount.
4. Performance fee crystallises on redeem only, pool-level HWM, paid in quote to the leader wallet.
5. Redeem liquidity: pay from free quote or queue; the leader has a one-call `sellInventoryForRedeems`. No forced liquidation by members in this release.
6. The chat fork is based on `origin/main` of `stawilabs/chat`, which already contains the Stawi finance module. The socialtrader module sits beside it; the two share the fact publisher.
7. The socialtrader Go service is rebuilt on Frame v3 rather than extended, because the `golang-patterns` skill and the chat platform both require Frame's lifecycle, datastore and queue abstractions.
8. Chain id 14601 (Sonic testnet) for all non-local configuration until audit.

## 9. Left to the builder

- Exact Postgres schema and migration numbering (follow `chat-loan-book` migrations style).
- Mobile WalletConnect project configuration; stub acceptable behind a flag if credentials are missing, with the read-only address fallback kept.
- NAV card cadence tuning and card copy.
- Whether `PoolFactory` lives behind `MarketFactory`'s admin or its own `DEFAULT_ADMIN` on the timelock (either is acceptable; keep the deployer keyless).

## 10. Acceptance

- `forge test` green including new pool invariants; `go test ./... -race` green with testcontainers; `flutter test` green in both apps; `govulncheck` reports no reachable vulnerabilities; CI on GitHub green from a clean clone.
- End-to-end script: create group room with pool metadata → add member → fact consumed → join card posted → member deposits via prepared tx → leader places and fills an order → NAV card posted → member removed → leave card → redeem settles.
- Audit's structured verification table re-run and every row PASS or explicitly accepted with mitigation.
