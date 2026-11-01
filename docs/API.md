# API

The service speaks the Connect protocol. Every procedure is `POST /socialtrader.v1.<Service>/<Method>` with a JSON body (`Content-Type: application/json`); responses use protojson lowerCamelCase. Errors are `{"code": "...", "message": "..."}` with the Connect code. The OpenAPI document is served at `GET /openapi.yaml`.

Source of truth: `proto/socialtrader/v1/*.proto`.

## Procedures

| Service | Method | Auth | Purpose |
|---------|--------|------|---------|
| MarketService | ListMarkets | public | Market catalog |
| MarketService | GetBook | public | Top of book with `asOfBlock` |
| PoolService | ListPools, GetPool | public | Pools with NAV, shares, members, tier |
| PoolService | GetMembership | public | A wallet's shares, share bps, value, queued shares, redeem preview |
| PoolService | GetPoolPerformance | public | NAV series, return bps, max drawdown bps, `tier`, `formulaVersion` |
| PoolService | PreparePoolDeposit, PreparePoolRedeem | public | Calldata for the wallet to sign (deposit supports EIP-2612 permit) |
| PoolService | PrepareLeaderOrder | public | `KIND_LIMIT`, `KIND_IOC`, `KIND_CANCEL`, `KIND_CLAIM`, `KIND_SELL_FOR_REDEEMS`, `KIND_SETTLE_QUEUE`; the contract enforces `onlyLeader` |
| PoolService | CreatePool | authenticated | Creates a pool for a chat room after verifying the caller is owner or admin of that room; leader is the caller's linked wallet |
| TradingService | PrepareTx | public | Direct trading intents: approve, deposit, withdraw, claim_to_free, place_limit, place_ioc, cancel (mint on local chains only) |
| TradingService | GetPortfolio | public | Vault balances per token |
| TradingService | GetSolvency | public | Vault held vs owed per token |
| LinkService | IssueNonce | authenticated | EIP-4361 message bound to the caller's profile and wallet |
| LinkService | LinkWallet | authenticated | Verifies the signature and single-use nonce, links the wallet |
| LinkService | GetLinkedWallet | authenticated | The caller's linked wallet |

"Public" procedures accept anonymous calls because a prepared transaction is useless without the user's signature. A presented bearer token is always verified.

## Tiers

`tier` is `indexed` or `finalized`. A value is `finalized` only when its block is at least `INDEXER_REORG_DEPTH` (default 10) behind the chain head. Clients must not show a green verified marker on `indexed` data.

## Agent discovery

| Path | Content |
|------|---------|
| `GET /v1/agent` | Chain id, version, network, markets, `capabilities`, and the procedures above |
| `GET /v1/agent/tools` | Function schemas for agent frameworks |
| `GET /v1/agent/playbook` | Step-by-step order flow |
| `GET /v1/system/capabilities` | `capabilities.socialtrader_create_pool` and the live market ids |
| `GET /healthz`, `GET /readyz` | Liveness; readiness requires Postgres and the chain RPC |

## Example

```bash
curl -s -X POST http://127.0.0.1:18081/socialtrader.v1.PoolService/PreparePoolDeposit \
  -H 'content-type: application/json' \
  -d '{"pool":"0x…","assets":"250000000","receiver":"0x…"}'
```

Returns `{"to","data","value","chainId","description"}` for `eth_sendTransaction`.
