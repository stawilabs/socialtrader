# SocialTrader

Sonic-native **social trading exchange**: full on-chain spot CLOB, verified performance, multi-market factory, AI-friendly APIs, non-custodial vault.

**Status:** [Production-ready for staging / testnet](docs/SHIP_READY.md) — operator isolation, correct fees, solvency metrics, on-chain leaderboard; mainnet after audit + timelock.

## One-command proof (deploy + trade + fees + agent + marketing)

```bash
export PATH="$HOME/.foundry/bin:$PATH"
bash scripts/e2e-revenue.sh
```

Then open:

| Surface | URL |
|---------|-----|
| **Marketing** (Hugo, 1inch-style) | http://127.0.0.1:8080/www/ or `make website-serve` |
| **Agent API** | http://127.0.0.1:8080/v1/agent |
| **Health** | http://127.0.0.1:8080/healthz |
| **Flutter app** | `cd apps/socialtrader && flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:8080` |

## Revenue

- **0.10% taker fee** on fills → `FeeRouter` → treasury  
- Automated check in `e2e-revenue.sh`  
- Details: [docs/REVENUE.md](docs/REVENUE.md)

## AI / agent trading

```bash
curl -s localhost:8080/v1/agent | jq .quickstart
curl -s -X POST localhost:8080/v1/agent/orders/prepare \
  -H 'content-type: application/json' \
  -d '{"market":"S_USDC","side":"buy","type":"limit","price":"2000000","base_amount":"1000000000000000000"}'
```

Full guide: [docs/AGENT_API.md](docs/AGENT_API.md)

## Repository

| Path | Role |
|------|------|
| `contracts/` | Vault, CLOB, FeeRouter, MarketFactory |
| `services/api/` | Go API (`cmd/api` — handlers → business → repository) |
| `apps/socialtrader/` | Flutter UI (web / mobile / desktop) |
| `website/` | Hugo marketing site (`make website` → `public/`) |
| `docs/` | Architecture, multi-market, agent, deploy, revenue |
| `scripts/` | `e2e-revenue.sh`, `dev-up.sh` |

## Docs index

| Doc | Topic |
|-----|--------|
| [SHIP_READY.md](docs/SHIP_READY.md) | **Can we deploy?** |
| [DEPLOY_CHECKLIST.md](docs/DEPLOY_CHECKLIST.md) | Local → testnet → mainnet |
| [AGENT_API.md](docs/AGENT_API.md) | AI order placement |
| [ARCHITECTURE.md](docs/ARCHITECTURE.md) | System design |
| [MULTI_MARKET.md](docs/MULTI_MARKET.md) | Add pairs |
| [PLATFORM_INTEGRATION.md](docs/PLATFORM_INTEGRATION.md) | Auth, profile, chat, payments |
| [REVENUE.md](docs/REVENUE.md) | Fees & treasury |
| [ONBOARDING.md](docs/ONBOARDING.md) | Operator bootstrap |
| [DESIGN.md](docs/DESIGN.md) | Full product design |

## Tests

```bash
make ci                 # contracts + go race + openapi
bash scripts/e2e-revenue.sh
```

## License

Proprietary — Stawi Labs.
