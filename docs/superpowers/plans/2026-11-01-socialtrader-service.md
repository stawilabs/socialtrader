# SocialTrader Service Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace `services/api` with a Frame v3 service that indexes pools and fills into Postgres, links chat rooms to pools by consuming the chat platform's membership facts and posting cards back, exposes a Connect RPC API, and closes every Go finding from the 2026-11-01 audit.

**Architecture:** One Frame service at `apps/default` with the `golang-patterns` layout (handlers → business → repository, `data.BaseModel` models, `datastore.BaseRepository`, Frame queues/events/background consumers). Chain access is read-only (`eth_call`, `eth_getLogs`) plus calldata preparation; the service never holds a key. Chat integration is two one-way flows: a queue subscriber on `chat.room.event.published`, and a service-principal Connect client that posts JSON-format text cards with `ChatService.SendEvent`.

**Tech Stack:** Go 1.26 (toolchain go1.26.9), `github.com/pitabwire/frame/v3 v3.0.0`, `github.com/antinvestor/common/v3 v3.0.0`, `connectrpc.com/connect/v2 v2.0.1`, `buf.build/go/protovalidate v1.4.0`, `gorm.io/gorm v1.31.2`, `github.com/ethereum/go-ethereum` ≥ v1.17.0, buf CLI, frametests + testpostgres for tests.

**Spec:** `docs/superpowers/specs/2026-11-01-group-pool-trading-design.md` §6

## Global Constraints

- Module path `github.com/stawilabs/socialtrader` (root `go.mod`); `go.work` uses `.`, `./gen/go/connectrpc`, `./gen/go/protocolbuffers`.
- Layering per `golang-patterns`: handlers never touch `ethclient` or SQL; business never imports `net/http`; all logging via `util.Log(ctx)`; infrastructure only through Frame managers.
- Every queue is a `Queue<X>Name` / `Queue<X>URI` config pair; `mem://` URIs are rejected when `cfg.Environment()` is staging or production.
- Idempotency everywhere: chat facts by `event_id`; chain events by `(chain_id, tx_hash, log_index)`.
- No wallet ever auto-enrolled: the service only prepares calldata and posts prompts.
- `govulncheck ./...` must report zero reachable vulnerabilities at the end of Task 12.
- Commit after each task with the trailer `Claude-Session: https://claude.ai/code/session_012SsyahWTdC9HqJr4rmKxPX`.

## Review Focus

1. Reorg: a block already indexed is replaced on chain. The indexer must delete and re-index from that height (Task 6 `TestIndexer_ReorgRewindsAndReindexes`).
2. A `MEMBER_ADDED` fact replayed twice must post exactly one card (Task 8 `TestChatLink_DuplicateFactPostsOnce`).
3. A fact for a room whose `group_id` is not a known pool must be acked and dropped, never retried forever (Task 8 `TestChatLink_UnknownPoolIsDropped`).
4. `LinkWallet` with a signature over a stale or foreign nonce must fail, and a wallet may be linked to only one profile at a time (Task 9 `TestLink_RejectsReplayedNonce`, `TestLink_WalletMovesBetweenProfiles`).
5. `X-Forwarded-For` from an untrusted peer must not change the rate-limit key (Task 11 `TestRateLimit_IgnoresSpoofedForwardedFor`).

---

## File Structure

```
go.mod, go.work, Makefile (SERVICE_NAME := socialtrader, APP_DIRS := apps/default, HAS_UI := false)
proto/buf.yaml (name buf.build/stawi/socialtrader), proto/buf.gen.go.yaml, proto/buf.gen.yaml
proto/socialtrader/v1/{markets,pools,trading,links}.proto
gen/go/{protocolbuffers,connectrpc}/...          # generated, committed
pkg/chain/        # moved from services/api/internal/chain + abi for StrategyPool/PoolFactory
apps/default/cmd/main.go
apps/default/config/config.go
apps/default/migrations/0001/*.sql
apps/default/service/models/{market,pool,pool_membership,pool_event,nav_snapshot,fill,wallet_link,chat_fact}.go
apps/default/service/repository/{migrate,market,pool,pool_membership,pool_event,nav_snapshot,fill,wallet_link,chat_fact}.go
apps/default/service/business/{markets,trading,pools,indexer,chatlink,cards,links}.go
apps/default/service/chat/{client.go,fake.go}    # ChatPoster interface + Connect adapter + fake
apps/default/service/queues/chat_facts.go
apps/default/service/events/pool_indexed.go
apps/default/service/handlers/{markets,pools,trading,links}.go
apps/default/tests/base_testsuite.go
apps/default/Dockerfile
```

`services/api` is deleted in Task 13 once parity tests pass. `scripts/e2e-revenue.sh` is updated in Task 13 to start the new binary.

---

### Task 1: Module skeleton, config, Frame bootstrap, health

**Files:**
- Create: `go.mod`, `go.work`, `Makefile`, `apps/default/cmd/main.go`, `apps/default/config/config.go`, `apps/default/service/repository/migrate.go`, `apps/default/migrations/0001/.keep`, `apps/default/tests/base_testsuite.go`
- Test: `apps/default/config/config_test.go`

**Interfaces:**
- Produces `type SocialTraderConfig struct { config.ConfigurationDefault; ChainRPCURL string env:"CHAIN_RPC_URL"; ChainID int64 env:"CHAIN_ID" envDefault:"14601"; AddressesFile string env:"ADDRESSES_FILE"; IndexerPollSeconds int env:"INDEXER_POLL_SECONDS" envDefault:"3"; IndexerReorgDepth uint64 env:"INDEXER_REORG_DEPTH" envDefault:"10"; ChatServiceURI string env:"CHAT_SERVICE_URI"; ChatServiceWorkloadAPITargetPath string env:"CHAT_SERVICE_WORKLOAD_API_TARGET_PATH" envDefault:"/ns/stawi/sa/service-chat"; QueueChatRoomEventsName string env:"QUEUE_CHAT_ROOM_EVENTS_NAME" envDefault:"chat.room.event.published"; QueueChatRoomEventsURI string env:"QUEUE_CHAT_ROOM_EVENTS_URI" envDefault:"mem://chat.room.event.published"; TrustedProxyCIDRs string env:"TRUSTED_PROXY_CIDRS"; CORSOrigins string env:"CORS_ORIGINS"; NavCardIntervalSeconds int env:"NAV_CARD_INTERVAL_SECONDS" envDefault:"3600" }` with `func (c *SocialTraderConfig) Validate() error` (joins errors; rejects `mem://` and empty `ChatServiceURI` when deployed unless `DoDatabaseMigrate()`).
- Produces `tests.BaseTestSuite` mirroring `/home/j/code/stawilabs/chat-socialtrader/apps/default/tests/base_testsuite.go` (Postgres only, no Keto) with `CreateService(t, dep) (ctx, *frame.Service)` and `GetRepoDeps(ctx, svc) (workerpool.Manager, pool.Pool)`.
- `main.go` follows the chat bootstrap verbatim in shape: `config.LoadWithOIDC[SocialTraderConfig]`, `frame.NewServiceWithContext(ctx, frame.WithConfig(&cfg), frame.WithDatastore())`, setup mode via `frame.ShouldRunSetup` → `frame.WithSetupTask(frame.SetupTaskMigrate, …)` + `frame.WithPermissionRegistration(descriptor)`; health check `health.DBChecker`; `svc.Run(ctx, "")`.

- [ ] **Step 1: Write failing tests** `TestConfig_DefaultsAreLocal` (ChainID 14601, poll 3, reorg 10, queue URI `mem://…`) and `TestConfig_ValidateRejectsMemQueueWhenDeployed` (set `Environment` to production → error mentions `QUEUE_CHAT_ROOM_EVENTS_URI`).
- [ ] **Step 2: Run** `go test ./apps/default/config/...` → FAIL (package missing).
- [ ] **Step 3: Implement** config, `main.go`, `migrate.go` (no models yet), test suite base. `go mod tidy`.
- [ ] **Step 4: Run** `go test ./apps/default/config/...` → PASS; `go build ./...` OK; `go run ./apps/default/cmd setup` against a local Postgres (`docker compose -f deploy/compose/docker-compose.yml up -d postgres`) completes.
- [ ] **Step 5: Commit** `feat(service): Frame v3 bootstrap, config, test suite base`.

### Task 2: Protos and generated code

**Files:**
- Create: `proto/buf.yaml`, `proto/buf.gen.go.yaml`, `proto/buf.gen.yaml`, `proto/socialtrader/v1/markets.proto`, `pools.proto`, `trading.proto`, `links.proto`
- Generate: `gen/go/protocolbuffers/...`, `gen/go/connectrpc/...` (vendored, committed; module names `buf.build/gen/go/stawi/socialtrader/protocolbuffers/go` and `.../connectrpc/go/v2`, wired in `go.work`)

**Interfaces (produced, exact):**
```proto
service MarketService { rpc ListMarkets(ListMarketsRequest) returns (ListMarketsResponse); rpc GetBook(GetBookRequest) returns (GetBookResponse); }
message Market { string id = 1; string symbol = 2; string market_id = 3; string base = 4; string quote = 5; string order_book = 6; string base_symbol = 7; string quote_symbol = 8; uint32 base_decimals = 9; uint32 quote_decimals = 10; string lot_size = 11; string min_notional = 12; uint32 taker_fee_bps = 13; bool active = 14; }
message BookLevel { string price = 1; string size = 2; }
message GetBookResponse { repeated BookLevel bids = 1; repeated BookLevel asks = 2; string last_trade_price = 3; string best_bid = 4; string best_ask = 5; uint64 as_of_block = 6; }

service PoolService {
  rpc ListPools(ListPoolsRequest) returns (ListPoolsResponse);
  rpc GetPool(GetPoolRequest) returns (GetPoolResponse);
  rpc GetMembership(GetMembershipRequest) returns (GetMembershipResponse);
  rpc GetPoolPerformance(GetPoolPerformanceRequest) returns (GetPoolPerformanceResponse);
  rpc PreparePoolDeposit(PreparePoolDepositRequest) returns (PreparedTx);
  rpc PreparePoolRedeem(PreparePoolRedeemRequest) returns (PreparedTx);
  rpc PrepareLeaderOrder(PrepareLeaderOrderRequest) returns (PreparedTx);
}
message Pool { string address = 1; string market_id = 2; string leader = 3; string room_ref = 4; string nav = 5; string nav_per_share = 6; string total_shares = 7; uint32 member_count = 8; uint32 performance_fee_bps = 9; uint32 min_leader_skin_bps = 10; string max_tvl_quote = 11; bool paused = 12; uint64 as_of_block = 13; string tier = 14; }
message Membership { string pool = 1; string wallet = 2; string shares = 3; string share_bps = 4; string value_quote = 5; string queued_shares = 6; }
message NavPoint { uint64 block = 1; google.protobuf.Timestamp at = 2; string nav_per_share = 3; string nav = 4; }
message GetPoolPerformanceResponse { repeated NavPoint series = 1; string return_bps = 2; string max_drawdown_bps = 3; uint64 as_of_block = 4; string tier = 5; string formula_version = 6; }
message PreparedTx { string to = 1; string data = 2; string value = 3; int64 chain_id = 4; string description = 5; }
message PreparePoolDepositRequest { string pool = 1; string assets = 2; string receiver = 3; Permit permit = 4; }
message Permit { string deadline = 1; uint32 v = 2; string r = 3; string s = 4; }
message PreparePoolRedeemRequest { string pool = 1; string shares = 2; string receiver = 3; }
message PrepareLeaderOrderRequest { string pool = 1; enum Kind { KIND_UNSPECIFIED = 0; LIMIT = 1; IOC = 2; CANCEL = 3; CLAIM = 4; SELL_FOR_REDEEMS = 5; } Kind kind = 2; bool is_bid = 3; string price = 4; string base_amount = 5; uint64 order_id = 6; uint32 max_levels = 7; string hint_price = 8; }

service TradingService { rpc PrepareTx(PrepareTxRequest) returns (PreparedTx); rpc GetPortfolio(GetPortfolioRequest) returns (GetPortfolioResponse); rpc GetSolvency(GetSolvencyRequest) returns (GetSolvencyResponse); }
message PrepareTxRequest { string intent = 1; map<string,string> params = 2; }   // intents as today: approve|deposit|withdraw|claim_to_free|place_limit|place_ioc|cancel|mint

service LinkService { rpc IssueNonce(IssueNonceRequest) returns (IssueNonceResponse); rpc LinkWallet(LinkWalletRequest) returns (LinkWalletResponse); rpc GetLinkedWallet(GetLinkedWalletRequest) returns (GetLinkedWalletResponse); }
message IssueNonceResponse { string nonce = 1; google.protobuf.Timestamp expires_at = 2; string message = 3; }  // message = full SIWE text to sign
message LinkWalletRequest { string wallet = 1; string signature = 2; }
```
Permissions use the same `common.v1` method option as `/home/j/code/stawilabs/chat-socialtrader/proto/chat/v1/chat.proto` (copy the option syntax; names `market_view`, `pool_view`, `pool_prepare`, `trading_prepare`, `link_manage`). Prepare and read RPCs are reachable anonymously (the function interceptor allows methods whose permission is marked public the way chat marks its public RPCs; copy that marker).

- [ ] **Step 1:** Write the four proto files and the buf configs (mirror `proto/buf.yaml` and `proto/buf.gen.go.yaml` from the chat fork, changing the module name).
- [ ] **Step 2: Run** `cd proto && buf lint && buf generate --template buf.gen.go.yaml`. Expected: `gen/go` populated, `go build ./...` OK.
- [ ] **Step 3: Commit** `feat(proto): socialtrader v1 services and generated Go`.

### Task 3: Models, migrations, repositories

**Files:**
- Create: the eight model files, eight repository files, `migrations/0001/20261101_init.sql` (indexes only; tables by GORM AutoMigrate through `dbManager.Migrate`)
- Test: `apps/default/service/repository/pool_event_test.go`, `wallet_link_test.go`, `chat_fact_test.go`

**Interfaces:**
- Models (all embed `data.BaseModel`): `Market{ID string; Symbol, MarketID, Base, Quote, OrderBook, BaseSymbol, QuoteSymbol string; BaseDecimals, QuoteDecimals uint8; LotSize, MinNotional string; TakerFeeBps uint16; Active bool}`; `Pool{Address string uniqueIndex; MarketID, Leader, RoomRef string index; PerformanceFeeBps, MinLeaderSkinBps uint16; MaxTvlQuote string; Paused bool; CreatedBlock uint64}`; `PoolMembership{PoolAddress, Wallet string uniqueIndex(pool,wallet); Shares, QueuedShares, CostBasisQuote string; LastBlock uint64}`; `PoolEvent{EventKey string uniqueIndex /* chainid:tx:logindex */; PoolAddress string index; Kind string /* deposited|redeemed|redeem_queued|redeem_cancelled|leader_order|fee_paid|paused|leader_replaced */; Block uint64 index; BlockHash, TxHash string; LogIndex uint; Payload datatypes.JSON; At time.Time}`; `NavSnapshot{PoolAddress string index(pool,block); Block uint64; BlockHash string; NavPerShare, Nav, TotalShares string; At time.Time}`; `Fill{EventKey string uniqueIndex; MarketID, Maker, Taker string index; TakerIsBuy bool; Price, BaseAmount, QuoteAmount, TakerFee, MakerFee string; Block uint64 index; BlockHash, TxHash string}`; `WalletLink{ProfileID string uniqueIndex; Wallet string uniqueIndex; LinkedAt time.Time}`; `LinkNonce{Nonce string uniqueIndex; ProfileID string index; ExpiresAt time.Time; Used bool}`; `ChatFact{EventID string uniqueIndex; RoomID, PoolAddress, Action string; ReceivedAt time.Time; Handled bool; LastError string}`.
- Repositories: `New<Model>Repository(ctx, dbPool, workMan)` embedding `datastore.BaseRepository[*models.X]` plus: `PoolEventRepository.InsertIfNew(ctx, e) (bool, error)` (ON CONFLICT DO NOTHING by `event_key`), `PoolEventRepository.DeleteFromBlock(ctx, block uint64) error`, `NavSnapshotRepository.DeleteFromBlock`, `FillRepository.DeleteFromBlock`, `FillRepository.InsertIfNew`, `PoolMembershipRepository.Upsert(ctx, m)`, `PoolMembershipRepository.ListByPool(ctx, pool)`, `WalletLinkRepository.GetByProfile / GetByWallet / Link(ctx, profile, wallet) (replaces any existing link for either side)`, `LinkNonceRepository.Consume(ctx, nonce, profile) (bool, error)` (single UPDATE … WHERE used=false AND expires_at>now RETURNING), `ChatFactRepository.InsertIfNew(ctx, f) (bool, error)`, `PoolRepository.GetByAddress / GetByRoomRef / ListActive`, `NavSnapshotRepository.Series(ctx, pool, fromBlock, limit)`, `IndexCursorRepository.Get/Set(ctx, name) (block uint64, hash string)` (model `IndexCursor{Name string uniqueIndex; Block uint64; BlockHash string}`; add to models).

- [ ] **Step 1: Write failing suite tests** (`frametests.WithTestDependencies` pattern): `TestPoolEvent_InsertIfNewIsIdempotent` (second insert returns false), `TestPoolEvent_DeleteFromBlockRemovesLaterRows`, `TestWalletLink_LinkReplacesBothSides` (link A→w1, B→w1 → A has none), `TestLinkNonce_ConsumeOnce` (second consume false; expired false), `TestChatFact_InsertIfNew`.
- [ ] **Step 2: Run** `go test ./apps/default/service/repository/...` → FAIL.
- [ ] **Step 3: Implement** models, `Migrate` registration, repositories.
- [ ] **Step 4: Run** → PASS (requires Docker for testpostgres).
- [ ] **Step 5: Commit** `feat(service): models, migrations and repositories for pools, fills, links, chat facts`.

### Task 4: Chain package: reader, ABIs, preparer (moved and extended)

**Files:**
- Move: `services/api/internal/chain/*` → `pkg/chain/` (keep `Reader`, `Preparer`, `Addresses`; drop `mint` from production preparers unless `Addresses.Network == "anvil"`).
- Create: `pkg/chain/pool_abi.go` (StrategyPool + PoolFactory ABIs: `deposit`, `depositWithPermit`, `redeem`, `settleQueue`, `cancelQueued`, `placeLimit`, `placeLimitHinted`, `placeIoc`, `cancel`, `claimToFree`, `sellInventoryForRedeems`, views `nav`, `navPerShare`, `totalShares`, `shares`, `queuedShares`, `leader`, `paused`, `performanceFeeBps`, `minLeaderSkinBps`, `maxTvlQuote`, `marketId`; factory `pools`, `poolCount`, `poolByRoomRef`; events as in `IStrategyPool` and `PoolCreated`), `pkg/chain/pool_reader.go`, `pkg/chain/pool_prepare.go`, `pkg/chain/logs.go` (`type LogSource interface { FilterLogs(ctx, q) ([]types.Log, error); BlockNumber(ctx) (uint64, error); HeaderByNumber(ctx, n) (*types.Header, error) }`).
- Test: `pkg/chain/pool_prepare_test.go`, `pkg/chain/pool_abi_test.go`

**Interfaces:**
- Produces `type PoolReader struct` with `Snapshot(ctx, pool common.Address, block *big.Int) (PoolSnapshot, error)` where `PoolSnapshot{Nav, NavPerShare, TotalShares *big.Int; Leader common.Address; Paused bool; PerformanceFeeBps, MinLeaderSkinBps uint16; MaxTvlQuote *big.Int; MarketID [32]byte}` and `Shares(ctx, pool, wallet, block) (shares, queued *big.Int, err)`.
- Produces `func (p *Preparer) PoolDeposit(pool, assets, receiver string, permit *Permit) (PreparedTx, error)`, `PoolRedeem(pool, shares, receiver)`, `PoolLeaderOrder(pool string, k LeaderOrderKind, args LeaderOrderArgs)`.
- Produces `func DecodePoolEvent(lg types.Log) (PoolEventDecoded, error)` and `func DecodeOrderMatched(lg types.Log) (FillDecoded, error)` (ABI-based, replacing the manual slicing in the old indexer).

- [ ] **Step 1: Write failing tests**: `TestPoolPrepare_DepositEncodesSelectorAndArgs` (compare against `abi.Pack` of the same ABI), `TestPoolPrepare_DepositWithPermitUsesPermitSelector`, `TestPoolPrepare_LeaderOrderKinds` (table: LIMIT→placeLimit, IOC→placeIoc with `max_levels` honoured, CANCEL, CLAIM, SELL_FOR_REDEEMS, hint→placeLimitHinted), `TestDecodePoolEvent_Deposited` (build a log with `abi.Events["Deposited"]` and decode), `TestDecodeOrderMatched_MatchesContractLayout`.
- [ ] **Step 2: Run** → FAIL. **Step 3: Implement.** **Step 4: Run** `go test ./pkg/chain/...` → PASS. **Step 5: Commit** `feat(chain): pool ABIs, reader, preparer; ABI-based event decoding`.

### Task 5: Markets and trading business + handlers (parity with old API)

**Files:**
- Create: `apps/default/service/business/markets.go`, `trading.go`; `handlers/markets.go`, `trading.go`
- Test: `business/trading_test.go` (fake reader), `handlers/markets_test.go` (connect in-memory server)

**Interfaces:**
- Produces `type MarketService struct` with `List(ctx) ([]*models.Market, error)`, `Get(ctx, id)`; loads from `chain.Addresses` at start into `MarketRepository`.
- Produces `type TradingService struct` with `Book(ctx, marketID) (chain.BookSnapshot, uint64, error)`, `Portfolio(ctx, wallet)`, `Prepare(ctx, intent, params)`, `Solvency(ctx)`; readers injected as `map[string]BookReader` interface (fakeable).
- Handler errors map: not found → `connect.CodeNotFound`; validation → `connect.CodeInvalidArgument` with the real reason (no more opaque "prepare failed"); chain unavailable → `connect.CodeUnavailable`.

- [ ] **Step 1: Write failing tests**: `TestTrading_PrepareReturnsReasonOnBadAmount` (error text contains `amount`), `TestTrading_BookFailsLoudWhenReaderMissing` (`CodeUnavailable`), `TestMarkets_ListReturnsActiveOnly`, handler test `TestMarketsHandler_GetBookRoundTrip` with a fake reader.
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(service): markets and trading services with Connect handlers`.

### Task 6: Pool indexer with reorg handling

**Files:**
- Create: `business/indexer.go`, `events/pool_indexed.go`
- Test: `business/indexer_test.go` (fake `chain.LogSource`)

**Interfaces:**
- Produces `type Indexer struct` constructed with `NewIndexer(src chain.LogSource, factory common.Address, books map[string]common.Address, repos IndexerRepos, eventsMan frevents.Manager, reorgDepth uint64)`; `Run(ctx, interval) error` for `frame.WithBackgroundConsumer`; `Poll(ctx) error` exported for tests.
- Poll algorithm: read cursor `(block, hash)`; if `HeaderByNumber(cursor.block).Hash != cursor.hash` → `DeleteFromBlock(cursor.block)` on fills, pool_events, nav_snapshots, rewind cursor by `reorgDepth`; scan `[cursor+1, head]` in ≤2000-block chunks for `PoolCreated` (factory), pool events (all known pools), `OrderMatched` (books); for each block touching a pool take a `PoolSnapshot` at that block and write `NavSnapshot`; update `PoolMembership` from `Deposited`/`Redeemed`/`RedeemQueued`/`RedeemCancelled` by calling `PoolReader.Shares` at that block; set cursor to `(head, hash(head))`; emit `pool.event.indexed` (`events.PoolIndexedEventName`) with payload `*eventsv1.PoolIndexed{pool, kind, event_key, block}` (define this proto in `proto/socialtrader/v1/events.proto`, add to Task 2 generation).
- Tier: `finalized` iff `block <= head - reorgDepth`.

- [ ] **Step 1: Write failing tests** with a scripted fake source: `TestIndexer_IndexesPoolCreatedThenDeposit` (membership shares updated, nav snapshot written, event emitted), `TestIndexer_IsIdempotentOnReplay` (same logs twice → same row counts), `TestIndexer_ReorgRewindsAndReindexes` (hash at cursor changes → rows from that block deleted, new logs indexed), `TestIndexer_ChunksLargeRanges` (fake records ranges ≤2000).
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(service): pool and fill indexer with reorg rewind`.

### Task 7: Pool service and handlers

**Files:**
- Create: `business/pools.go`, `handlers/pools.go`
- Test: `business/pools_test.go`, `handlers/pools_test.go`

**Interfaces:**
- Produces `PoolService` with `List(ctx)`, `Get(ctx, addr)`, `Membership(ctx, addr, wallet)`, `Performance(ctx, addr, from, limit) (series, returnBps, maxDrawdownBps, asOf, tier)`, `PrepareDeposit/PrepareRedeem/PrepareLeaderOrder` (delegating to `chain.Preparer`); `return_bps = (last.navPerShare - first.navPerShare) * 1e4 / first.navPerShare`; `max_drawdown_bps` = max peak-to-trough over the series; `formula_version = "pool-nav-v1"`.
- `PrepareLeaderOrder` verifies `pool.leader` equals the caller's linked wallet when the call is authenticated; anonymous calls are allowed (the contract enforces `onlyLeader`).

- [ ] **Step 1: Write failing tests**: `TestPools_PerformanceReturnAndDrawdown` (series 1.0,1.2,0.9,1.1 → return 1000 bps, drawdown 2500 bps), `TestPools_TierFinalizedOnlyBehindReorgDepth`, `TestPools_PrepareDepositBuildsCalldata`, handler round trip `TestPoolsHandler_GetMembership`.
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(service): pool queries, performance series and prepare endpoints`.

### Task 7b: CreatePool RPC executed by the service's creator key

**Files:**
- Modify: `proto/socialtrader/v1/pools.proto` (add `rpc CreatePool(CreatePoolRequest) returns (CreatePoolResponse)`; `CreatePoolRequest{ string room_ref = 1; string market_id = 2; uint32 performance_fee_bps = 3; uint32 min_leader_skin_bps = 4; string max_tvl_quote = 5; }`; `CreatePoolResponse{ string pool = 1; string tx_hash = 2; }`; permission `pool_create`, authenticated callers only), `apps/default/config/config.go` (`PoolCreatorKeyFile string env:"POOL_CREATOR_KEY_FILE"`; empty disables the RPC with `CodeFailedPrecondition`), `pkg/chain/signer.go` (`type Signer` wrapping a go-ethereum `bind.TransactOpts` loaded from the key file; the ONLY key the service ever holds, and it holds only `POOL_CREATOR_ROLE`), `business/pools.go` (`CreatePool(ctx, profileID, req)`: leader = caller's linked wallet, required; sends `PoolFactory.createPool`, waits for the receipt, returns the pool address from `PoolCreated`), `handlers/pools.go`.
- Test: `business/pools_create_test.go` (fake factory transactor; asserts leader is the caller's linked wallet, that an unlinked caller gets `CodeFailedPrecondition`, that fee above 2000 is rejected before sending), `pkg/chain/signer_test.go` (loads a keyfile, signs a tx for chain 14601).

- [ ] **Step 1: Write failing tests.** **Step 2: RED.** **Step 3: Implement.** **Step 4: GREEN.** **Step 5: Commit** `feat(service): CreatePool with the service's pool-creator key`.

Expose `socialtrader_create_pool: true|false` in the agent discovery / capabilities JSON (Task 10) so the chat app can gate its "Trading group" toggle.

### Task 8: Chat link: fact subscriber and card poster

**Files:**
- Create: `service/chat/client.go` (`type Poster interface { PostCard(ctx, roomID string, card Card) error; ResolveProfiles(ctx, roomID string, subscriptionIDs []string) (map[string]string, error) }`, Connect adapter over `chatv1connect.ChatServiceClient` from `buf.build/gen/go/stawi/chat/connectrpc/go/v2` built with `connection.NewServiceClient(ctx, &cfg, common.ServiceTarget{Endpoint: cfg.ChatServiceURI, WorkloadAPITargetPath: cfg.ChatServiceWorkloadAPITargetPath, ServiceID: servicecatalog.ServiceChat}, chatv1connect.NewChatServiceClient)`; `service/chat/fake.go`), `business/chatlink.go`, `business/cards.go`, `queues/chat_facts.go`, `events/pool_cards.go`
- Test: `business/chatlink_test.go`, `business/cards_test.go`

**Interfaces:**
- Fact payload: copy the JSON struct from `/home/j/code/stawilabs/chat-socialtrader/apps/default/service/events/room_event_published.go` into `business/chatfact.go` as `type RoomEventFact` (fields `event_id, room_id, group_id, subscription_id, profile_id, room_event_type, payload_type, sent_at, room_change{action, actor_subscription_id, target_subscription_ids}`).
- `Card` is sent as `RoomEvent{Type: ROOM_EVENT_TYPE_MESSAGE, Text: TextContent{Body: <json>, Format: "json"}}` where body is `{"socialtrader":{"kind":"pool_join_prompt"|"pool_leave_prompt"|"pool_nav"|"pool_fill","v":1, ...}}`. Exact shapes:
  - `pool_join_prompt`: `{pool, market_symbol, nav_per_share, member_count, suggested_assets, deposit_path:"/v1/pools/{pool}/prepare-deposit"}` (no per-member fields: the app resolves its own position through authenticated `GetMembership`)
  - `pool_leave_prompt`: `{pool, room_ref, redeem_path}` (never shares or value: holdings are not posted into a room)
  - `pool_nav`: `{pool, nav, nav_per_share, return_bps, tier, as_of_block}`
  - `pool_fill`: `{pool, side, price, base_amount, quote_amount, tx_hash, block}`
- `ChatLink.Handle(ctx, fact RoomEventFact) error`: insert `ChatFact` (drop if duplicate); resolve `group_id` → pool via `PoolRepository.GetByRoomRef` or by address (drop if unknown, mark handled); on `MEMBER_ADDED` resolve target profiles → wallets → post one `pool_join_prompt` per target (suggested_assets empty; the app fills the default); on `MEMBER_REMOVED` post `pool_leave_prompt` for targets holding shares; mark handled; return error only on transport failure to chat (so the queue redelivers).
- `queues.NewChatFactsHandler(link)` implements `queue.SubscribeWorker.Handle(ctx, headers, payload)`; skips payloads without `event_id`.
- `events.NewPoolCardsHandler` consumes `pool.event.indexed`: `leader_order` fills → `pool_fill` card; `deposited/redeemed` → refresh; a `pool_nav` card at most once per `NavCardIntervalSeconds` per pool (last-posted time kept on `Pool` as `LastNavCardAt`).

- [ ] **Step 1: Write failing tests** with `chat.Fake`: `TestChatLink_MemberAddedPostsJoinPrompt`, `TestChatLink_DuplicateFactPostsOnce`, `TestChatLink_UnknownPoolIsDropped` (returns nil, no post), `TestChatLink_MemberRemovedOnlyForShareholders`, `TestChatLink_TransportErrorIsReturned`, `TestCards_NavCardRateLimited`.
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(service): chat membership facts drive pool join/leave cards`.

### Task 9: Wallet links (SIWE)

**Files:**
- Create: `business/links.go`, `handlers/links.go`
- Test: `business/links_test.go`

**Interfaces:**
- `IssueNonce(ctx, profileID) (nonce, expires, message)`; message is EIP-4361 text with domain from `cfg.Name()`, `uri`, `chain_id`, `nonce`, `issued_at`, `expiration_time` (10 minutes).
- `LinkWallet(ctx, profileID, wallet, signature)`: recover signer from EIP-191 hash of the stored message; wallet must equal signer (EIP-55 compare); `LinkNonceRepository.Consume` must return true; then `WalletLinkRepository.Link`.
- Profile id comes from `security.ClaimsFromContext(ctx).GetProfileID()`; unauthenticated → `connect.CodeUnauthenticated`.

- [ ] **Step 1: Write failing tests**: `TestLink_HappyPath` (sign with `crypto.Sign` test key), `TestLink_RejectsWrongSigner`, `TestLink_RejectsReplayedNonce`, `TestLink_RejectsExpiredNonce`, `TestLink_WalletMovesBetweenProfiles`.
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(service): SIWE wallet linking`.

### Task 10: Wire everything in main.go; Connect server; agent façade

**Files:**
- Modify: `apps/default/cmd/main.go`
- Create: `apps/default/service/handlers/agent.go` (JSON discovery doc `/v1/agent`, `/v1/agent/tools`, `/v1/agent/playbook` served from the same mux; prepare endpoints point at the Connect procedures' JSON form), `apps/default/spec/socialtrader.openapi.yaml` (generated by buf, embedded, served at `/openapi.yaml`)
- Test: `apps/default/tests/boot_test.go` (service boots with mem queues and a fake chain source; `/healthz` 200; `/openapi.yaml` 200; `/v1/agent` lists markets)

- [ ] **Step 1: Write failing boot test.** **Step 2: RED.** **Step 3: Implement** options: `frame.WithHTTPHandler(connectHandler)`, `frame.WithRegisterSubscriber(cfg.QueueChatRoomEventsName, cfg.QueueChatRoomEventsURI, queues.NewChatFactsHandler(link))`, `frame.WithRegisterEvents(events.NewPoolCardsHandler(...))`, `frame.WithBackgroundConsumer(indexer.Run)`; interceptors as in the chat `setupConnectServer` with `permissions.BuildProcedureMap`. **Step 4: GREEN.** **Step 5: Commit** `feat(service): wire indexer, chat link, Connect API and agent façade`.

### Task 11: Edge hardening: CORS, rate limit, metrics, readiness

**Files:**
- Create: `pkg/httpx/cors.go`, `pkg/httpx/ratelimit.go`
- Test: `pkg/httpx/cors_test.go`, `pkg/httpx/ratelimit_test.go`

**Interfaces:**
- `NewCORS(allowed []string) func(http.Handler) http.Handler`: exact-match allowlist; `*` only when the list is exactly `["*"]`; non-listed origin gets no `Access-Control-Allow-Origin` header.
- `NewRateLimiter(rps float64, burst int, trusted []*net.IPNet, maxVisitors int)`: key = `RemoteAddr` host unless `RemoteAddr` is within `trusted`, then the right-most `X-Forwarded-For` hop not in `trusted`; evicts least-recently-seen when `len(visitors) > maxVisitors`.
- Metrics come from Frame's OpenTelemetry (connect interceptor labels by procedure); the hand-rolled registry is deleted. `readyz`: Frame health with `health.DBChecker` plus a `ChainChecker` (`BlockNumber` within 3 s).

- [ ] **Step 1: Write failing tests**: `TestCORS_ReflectsOnlyListedOrigin`, `TestCORS_WildcardOnlyWhenAlone`, `TestRateLimit_IgnoresSpoofedForwardedFor`, `TestRateLimit_UsesForwardedForFromTrustedProxy`, `TestRateLimit_EvictsWhenFull`.
- [ ] **Step 2–5:** RED, implement, GREEN, commit `feat(service): exact CORS allowlist, proxy-aware bounded rate limiter, chain readiness`.

### Task 12: Dependencies and toolchain

- [ ] **Step 1:** `go get github.com/ethereum/go-ethereum@latest` (≥ v1.17.0), `go mod tidy`, set `toolchain go1.26.9` or newer in `go.mod`.
- [ ] **Step 2: Run** `govulncheck ./...`. Expected: `No vulnerabilities found` for reachable code. `go test ./... -race` PASS.
- [ ] **Step 3: Commit** `chore(service): current toolchain and go-ethereum, govulncheck clean`.

### Task 13: Dockerfile, scripts, CI, remove legacy service

**Files:**
- Create: `apps/default/Dockerfile` (copy the chat Dockerfile shape: builder `golang:1.26.9`, static chainguard final, `COPY migrations`, `ENTRYPOINT ["/drone"]`).
- Modify: `scripts/e2e-revenue.sh` (build and run `./apps/default/cmd` with `DO_SETUP` against a Postgres started by `deploy/compose/docker-compose.yml`; assert `/healthz`, `GET /socialtrader.v1.MarketService/ListMarkets` JSON, pool creation through `cast` then `GetPool` shows it, membership after a deposit), `.github/workflows/ci.yml` (Go job runs `go test ./... -race` with Docker available; add `govulncheck`), `Makefile` (common include), `deploy/compose/docker-compose.yml` (drop NATS/Valkey; keep Postgres; add the service).
- Delete: `services/api/` (after `scripts/e2e-revenue.sh` passes against the new service).

- [ ] **Step 1:** Update the script and CI. **Step 2: Run** `bash scripts/e2e-revenue.sh` → `E2E REVENUE PATH PASSED` plus the new pool assertions. **Step 3:** Delete `services/api`; `go build ./...`; `make ci`. **Step 4: Commit** `feat(service): Dockerfile, e2e against the Frame service, remove legacy API`.
