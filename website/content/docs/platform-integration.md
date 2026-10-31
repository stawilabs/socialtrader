---
title: "Platform integration"
description: "Auth profile chat notify payments"
---

# Platform integration (profile, auth, notifications, payments, chat)

SocialTrader **reuses** existing Stawi / Antinvestor capabilities instead of rebuilding them.

## Port pattern

All integrations live behind interfaces in:

```text
services/api/internal/platform/ports.go
```

| Port | Purpose | Production target |
|------|---------|-------------------|
| `AuthPort` | Sessions, SIWE, OIDC | antinvestor auth + common interceptors |
| `ProfilePort` | Handles, avatars, bios | antinvestor profile Connect |
| `NotificationPort` | Fills, copy alerts | antinvestor notification |
| `PaymentPort` | Fiat on-ramp only | payments / on-ramp provider |
| `ChatPort` | Trader rooms / support | `github.com/stawilabs/chat` |

LP-1.0 uses **Noop** implementations. Trading does not require them.

## Consistency rules

1. **Do not put profile/auth logic in OrderBook contracts.**
2. **Do not put chat messages on-chain** (cost + privacy).
3. **Do not let PaymentPort touch AssetVault admin roles.**
4. **Link wallets to profiles** off-chain (SIWE / `linkWallet` when ProfileRegistry ships).
5. **On-chain verified PnL** is separate from **platform Verified badge** (KYC).

## Auth flow (target)

```text
Client → API (Authorization: Bearer …)
       → AuthPort.AuthenticateRequest
       → Identity{SubjectID, Wallet, TenantID}
       → business layer (optional personalization)
```

Public market data remains unauthenticated. Prepare-tx does not require session (wallet signature is the auth).

## Notifications (target)

On fill (indexer):

```text
indexer → NATS chain.fill → notifier worker
        → NotificationPort.Notify(user, template=fill, payload)
```

## Chat (target)

```text
ChatPort.EnsureTraderChannel(traderWallet, followerUserID)
→ stawilabs/chat CreateRoom / channel
```

UI “Message trader” button calls API that uses ChatPort.

## Payments (target)

```text
PaymentPort.CreateOnRampSession → redirect user → user receives USDC in wallet
→ user deposit() into AssetVault
```

Never: payment provider deposits into protocol hot wallet as user custody.

## Migrating from Noop → real

1. Implement adapter in `internal/platform/adapters/` (e.g. `profile_connect.go`).
2. Wire in `cmd/api/main.go` from env URLs (Frame service targets).
3. Keep interfaces stable; add methods only when needed.
4. Add integration tests with mocks of Connect clients; contract tests against sandbox.

## API surface

`GET /v1/platform/capabilities` reports which ports are live (`noop` vs `connect`).

## Directory convention (future Frame monorepo)

```text
apps/default/service/
  handlers/
  business/
  repository/
  models/
  platform/     # adapters
```

Current `services/api/internal/*` maps 1:1 to that layout for an easy lift into Frame blueprint.
