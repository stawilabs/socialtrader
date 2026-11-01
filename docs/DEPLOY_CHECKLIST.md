# Deploy checklist

## A. Local and CI (must pass before any public network)

```bash
export PATH="$HOME/.foundry/bin:$PATH"
make ci                      # contracts, Go (race, testcontainers), govulncheck, OpenAPI, Flutter
bash scripts/e2e-revenue.sh  # anvil → deploy → trade → Postgres → service → pool created, joined, indexed
```

Expected last line: `E2E REVENUE PATH PASSED … member_shares=…`.

## B. Sonic testnet (chain id 14601), mock tokens

1. Fund a deployer key from the Sonic testnet faucet.
2. Deploy:

```bash
export RPC_URL=https://rpc.testnet.soniclabs.com
export PRIVATE_KEY=0x…  ADMIN=0x…  TREASURY=0x…  PAUSER=0x…  POOL_CREATOR=0x…
export DEPLOY_MOCKS=true
cd contracts && forge script script/DeployLP1.s.sol:DeployLP1 --rpc-url $RPC_URL --private-key $PRIVATE_KEY --broadcast -vv
```

3. Write the printed addresses into `contracts/deployments/sonic-testnet/addresses.json` (same shape as the local file the e2e script writes; include the `markets` map).
4. Service: Postgres, then

```bash
export CHAIN_RPC_URL=$RPC_URL CHAIN_ID=14601 ADDRESSES_FILE=…/addresses.json INDEXER_START_BLOCK=<deploy block>
export POOL_CREATOR_KEY_FILE=/run/secrets/pool-creator.key      # the POOL_CREATOR account; nothing else
export CHAT_SERVICE_URI=… CHAT_SERVICE_WORKLOAD_API_TARGET_PATH=…
export QUEUE_CHAT_ROOM_EVENTS_URI=<redis|nats|amqp|kafka URI>   # mem:// is refused when deployed
export CORS_ORIGINS=https://app.example,https://chat.example   PUBLIC_ORIGIN=https://api.example
export TRUSTED_PROXY_CIDRS=<ingress CIDR>
/drone setup && /drone                                           # container entrypoint; or go run ./apps/default/cmd
```

5. Chat service: set `SOCIALTRADER_SERVICE_URI`, grant the socialtrader service principal `socialtrader_card_post` and `socialtrader_room_bind` in Keto, point `QUEUE_ROOM_EVENT_PUBLISHED_*` at the same queue the service consumes.
6. Clients: terminal `--dart-define=API_BASE_URL=https://api.example`; chat app `SOCIALTRADER_URL`; set `WALLETCONNECT_PROJECT_ID` on both for mobile signing.
7. Smoke: `curl $API/readyz` is 200; `GET /v1/system/capabilities` shows `socialtrader_create_pool: true`; create a group from the chat app, join from a second account, confirm the join card and the indexed membership.

## C. Mainnet (only after every item below)

| Gate | Required |
|------|----------|
| External audit | `AssetVault`, `OrderBook`, `StrategyPool`, `PoolFactory`, `FeeRouter`, `MarketFactory`, `MarketRegistry` |
| Governance | `USE_TIMELOCK=true`, `TIMELOCK_MIN_DELAY≥86400`; `ADMIN` is the multisig that will propose; `PAUSER` is a separate hot key; `POOL_CREATOR` is the service's dedicated account |
| Tokens | `DEPLOY_MOCKS=false`, `USDC=`, `WS=` canonical addresses; `TVL_CAP_USDC`, `TVL_CAP_WS` conservative |
| Features | `FEATURE_STRATEGY_POOL` stays off until pools are enabled by a timelocked proposal |
| Monitoring | `deploy/monitoring/alerts.yml` loaded; `/readyz` probed; solvency, indexer lag and NAV alerts routed to on-call |
| Protos | `buf.build/stawi/socialtrader` published so the chat fork consumes the BSR module, not a vendored copy |
| Legal | Geo and disclaimer copy on the marketing site and in the apps |

Deploy command shape is the same as B with the variables above. After broadcast, verify with the role matrix test as a template: the deployer must hold no role except proposer on the timelock (`test/script/DeployLP1.t.sol` shows the expected matrix).

## D. Rollback and incident levers

- Pause matching per market: `MarketRegistry.setMatchingPaused` (timelock); withdrawals keep working.
- Pause deposits/withdrawals/claims: `AssetVault.set*Paused` (hot `PAUSER`).
- Pause a pool, cap its TVL, or replace its leader while paused: pool admin (timelock).
- Revoke a market operator and return stranded reserves: `setMarketOperator(…, false)` then `forceRelease` (timelock).
- Service: stop the indexer by scaling to zero; data is in Postgres and the cursor resumes with a reorg check. A chain that no longer has the block at the cursor is treated as a reorg; when nothing stored within the rewind bound matches the chain (the database outlived its chain, or a node was pointed at a different network) the indexer refuses every poll with `cursor reset required` rather than re-indexing over foreign data. Resolve by clearing the index cursor and the derived tables, or by recreating the schema.
