# Agent API

Agents discover everything from one document and then call the same Connect procedures humans use. Nothing moves funds without a signature from the user's wallet; never send keys to this service.

```bash
curl -s $API/v1/agent | jq .
curl -s $API/v1/agent/tools | jq .      # function schemas
curl -s $API/v1/agent/playbook | jq .   # ordered steps
```

## Flow

1. `GET /v1/agent`: chain id, network, markets (with `price_scale`, lot size, min notional), capabilities, procedure paths.
2. `POST /socialtrader.v1.MarketService/GetBook` `{"marketId":"S_USDC"}`.
3. `POST /socialtrader.v1.TradingService/PrepareTx` with `{"intent":"place_limit","params":{"market":"S_USDC","side":"buy","price":"2000000","base_amount":"1000000000000000000"}}` (or `place_ioc`, `cancel`, `approve`, `deposit`, `withdraw`, `claim_to_free`).
4. `eth_sendTransaction` from the user's wallet with the returned `to`, `data`, `chainId`.
5. For groups: `PoolService.ListPools`, `GetPoolPerformance`, then `PreparePoolDeposit` or `PreparePoolRedeem`; a leader agent uses `PrepareLeaderOrder`.

Prices are quote raw units per `1e18` base (`2000000` = 2 USDC per wS with 6 quote decimals). Validation errors return the real reason (`invalid_argument`), chain outages return `unavailable` without internal detail.

Rules: never show `tier: indexed` data as verified; respect `min_notional` and `lot_size`; a `FillCapReached` revert means the order would still cross after the per-transaction fill cap, so resubmit smaller or as IOC.
