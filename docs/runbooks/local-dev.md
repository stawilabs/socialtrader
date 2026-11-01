# Local development

## Prerequisites

- Go (version in `go.mod`), Docker (Postgres via compose; testcontainers for Go tests)
- Foundry: `curl -L https://foundry.paradigm.xyz | bash && foundryup`
- Flutter stable for `apps/socialtrader`

## Contracts

```bash
export PATH="$HOME/.foundry/bin:$PATH"
cd contracts && forge test -vv
```

## Service

```bash
make up                                   # Postgres
export DATABASE_URL=postgres://socialtrader:socialtrader@127.0.0.1:5432/socialtrader
export CHAIN_RPC_URL=http://127.0.0.1:8545 CHAIN_ID=31337 INDEXER_START_BLOCK=0
export ADDRESSES_FILE=contracts/deployments/local/addresses.json
go run ./apps/default/cmd setup           # migrations + permission registration
go run ./apps/default/cmd                 # serve
curl -s localhost:18081/healthz; curl -s localhost:18081/readyz
curl -s localhost:18081/v1/agent | jq .capabilities
go test ./... -race -count=1 -p 1         # needs Docker
make down
```

Or let `bash scripts/e2e-revenue.sh` do all of the above against a fresh Anvil.

## Terminal app

```bash
cd apps/socialtrader && flutter analyze && flutter test
flutter run -d chrome --dart-define=API_BASE_URL=http://127.0.0.1:18081
```

## Full CI gate

```bash
make ci
```
