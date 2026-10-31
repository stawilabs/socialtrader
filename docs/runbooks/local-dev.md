# Local development

## Prerequisites

- Go 1.22+
- Foundry (`forge`) — `curl -L https://foundry.paradigm.xyz | bash && foundryup`
- Docker (optional for compose)

## Contracts

```bash
export PATH="$HOME/.foundry/bin:$PATH"
cd contracts
forge test -vv
```

## API

```bash
cd services/api
go test ./... -race
go run ./cmd/api
curl -s localhost:8080/healthz
curl -s localhost:8080/v1/system/flags
```

## Compose (Postgres, NATS, Valkey)

```bash
make up
# later sprints wire indexer/api to these services
make down
```

## Full CI gate

```bash
make ci
```
