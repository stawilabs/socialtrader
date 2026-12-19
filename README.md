# SocialTrader

Trading groups on Sonic. A group is a chat room bound to an on-chain **StrategyPool**: members commit funds once and hold shares, the group leader trades the shared pool on a fully on-chain spot order book, and performance is read from on-chain NAV only.

**Status:** see [docs/SHIP_READY.md](docs/SHIP_READY.md). Not audited externally; testnet (Sonic, chain id 14601) and local Anvil only until then.

## What is here

| Path | Role |
|------|------|
| `contracts/` | `AssetVault`, `OrderBook`, `FeeRouter`, `MarketFactory`, `MarketRegistry`, `FeatureGate`, `StrategyPool`, `PoolFactory` (Foundry) |
| `apps/default/` | Go service on Frame v3: Connect RPC API, pool and fill indexer (Postgres), chat link, SIWE wallet links, pool creation |
| `apps/socialtrader/` | Flutter terminal: browse groups, pool detail with join / redeem, leader order entry, direct trading, portfolio |
| `proto/socialtrader/v1/` | API contract (`MarketService`, `PoolService`, `TradingService`, `LinkService`); Go generated into `gen/` |
| `pkg/chain`, `pkg/httpx` | Read-only chain access and calldata preparation; CORS and rate limiting |
| `scripts/e2e-revenue.sh` | Anvil → deploy → trade → fees → service → pool created, joined and indexed |
| `website/` | Hugo marketing site |
| `docs/` | Architecture, design, API, onboarding, governance, plans and specs |

The member experience lives in the chat application: the `stawilabs/chat` fork on branch `feat/socialtrader` adds a `socialtrader` module (room binding, pool cards, join and leave sheets, leader sheet, wallet link). See [docs/PLATFORM_INTEGRATION.md](docs/PLATFORM_INTEGRATION.md).

## How a group works

1. A leader creates a pool for a chat room (`PoolService.CreatePool`; the service's pool-creator key signs `PoolFactory.createPool`, nothing else).
2. The room is bound to the pool server-side after the caller is verified as the pool leader. Membership changes publish a durable fact the service consumes.
3. A new member sees a join card, commits an amount, and signs one transaction (`depositWithPermit`). They now hold pool shares.
4. The leader trades through the pool; the pool is the trader on the order book. Gas does not depend on member count.
5. Redeems pay from free quote or queue; after 24 hours anyone may sell inventory for queued redeems. A performance fee applies only above the pool's high-water mark.

Non-custodial throughout: the service prepares calldata and the user's wallet signs. No key the service holds can move member funds.

## Run it locally

```bash
export PATH="$HOME/.foundry/bin:$PATH"
bash scripts/e2e-revenue.sh          # anvil + deploy + trade + Postgres + service + pool flow
```

Then:

```bash
curl -s localhost:18081/v1/agent | jq .
curl -s -X POST localhost:18081/socialtrader.v1.PoolService/ListPools -H 'content-type: application/json' -d '{}'
cd apps/socialtrader && flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:18081
```

Details: [docs/ONBOARDING.md](docs/ONBOARDING.md).

## Tests

```bash
make ci          # forge fmt/test, golangci-lint, go test -race (testcontainers), govulncheck, OpenAPI, flutter analyze/test
make e2e-revenue # end-to-end on Anvil
```

## Docs

| Doc | Topic |
|-----|-------|
| [SHIP_READY.md](docs/SHIP_READY.md) | Readiness verdict and conditions |
| [ARCHITECTURE.md](docs/ARCHITECTURE.md) | System design |
| [API.md](docs/API.md) | Connect procedures and agent discovery |
| [ONBOARDING.md](docs/ONBOARDING.md) | Local and testnet setup |
| [PLATFORM_INTEGRATION.md](docs/PLATFORM_INTEGRATION.md) | Chat module, facts, cards, wallet links |
| [GOVERNANCE_AND_OPS.md](docs/GOVERNANCE_AND_OPS.md) | Roles, timelock, incident levers |
| [REVENUE.md](docs/REVENUE.md) | Taker fee and pool performance fee |
| [DESIGN.md](docs/DESIGN.md) | Original protocol and product design |
| [superpowers/specs](docs/superpowers/specs/) | Group pool trading design (2026-11-01) |

## License

[Apache License 2.0](LICENSE)
