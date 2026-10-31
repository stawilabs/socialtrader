---
title: "HTTP API"
description: "REST surface for clients and agents"
---

# Public HTTP API (`/v1`)

Version **v1 is additive-only**. Clients must ignore unknown fields.

Base URL example: `http://127.0.0.1:8080`

## System

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| GET | `/healthz` | no | Liveness |
| GET | `/readyz` | no | Readiness |
| GET | `/v1/system/status` | no | Chain head, degraded, version |
| GET | `/v1/system/flags` | no | UX feature flags |
| GET | `/v1/system/capabilities` | no | Markets list summary |
| GET | `/v1/system/addresses` | no | Deploy address book |
| GET | `/v1/platform/capabilities` | no | Auth/profile/chat/payment port status |

## Markets (multi-market)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/v1/markets` | All active markets |
| GET | `/v1/markets/{id}` | Market metadata (fees, decimals, risk label) |
| GET | `/v1/markets/{id}/book` | Top of book for that OrderBook |

## Portfolio & trading

| Method | Path | Description |
|--------|------|-------------|
| GET | `/v1/portfolio/{address}` | Vault free/reserved/claimable by symbol |
| POST | `/v1/tx/prepare` | Build calldata (non-custodial) |

### Prepare body

```json
{
  "intent": "place_limit",
  "params": {
    "market": "S_USDC",
    "side": "buy",
    "price": "2000000",
    "base_amount": "1000000000000000000"
  }
}
```

Intents: `approve`, `deposit`, `withdraw`, `claim_to_free`, `place_limit`, `place_ioc`, `cancel`, `mint` (local mocks only).

## Stubs (501 FEATURE_DISABLED until flags on)

- `/v1/social/*`
- `/v1/copy/*`
- `/v1/referrals/*`

## Error shape

```json
{
  "error": "CODE",
  "message": "human readable",
  "feature": "optional",
  "request_id": "optional"
}
```

## Scale notes

- Book endpoints should be cached (Valkey) with short TTL once Frame cache is enabled.
- Prefer WebSocket/SSE later for book deltas; REST is correct for LP-1.0.
- Never put private keys in requests.
