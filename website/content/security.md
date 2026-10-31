---
title: "Security"
description: "SocialTrader security model — non-custodial design, threat model, roles, audits, and operational controls."
layout: single
---

## Security is the product

Social trading fails when users cannot trust performance or custody. SocialTrader is designed so **trust is structural**, not marketing copy.

---

## Non-negotiables

1. **No custody of user private keys.** The API returns `to` + `data`; wallets sign.  
2. **Settlement on-chain.** Matching and balances live in contracts on Sonic.  
3. **Least privilege roles.** OrderBooks are vault operators; they cannot arbitrary withdraw user free balances.  
4. **Fail closed on risk.** TVL caps, market pause, matching pause, open-order caps.  
5. **Progressive production.** Low caps → testnet soak → audit → mainnet raise.

---

## Trust boundaries

```text
┌──────────────┐     prepare only      ┌─────────────┐
│  User wallet │ ◄──────────────────── │   Go API    │
└──────┬───────┘                       └──────▲──────┘
       │ sign + send                          │ eth_call
       ▼                                      │
┌─────────────────────────────────────────────┴──────┐
│  Sonic L1                                           │
│  AssetVault · OrderBook · FeeRouter · MarketFactory │
└─────────────────────────────────────────────────────┘

Platform services (auth, chat, profile, notify, payments)
  → never hold CLOB admin keys for user funds
  → never move vault balances without user signature
```

---

## AssetVault model

Balances use three buckets per user per token:

| Bucket | Meaning | User withdraw? |
|--------|---------|----------------|
| **free** | Unencumbered | Yes |
| **reserved** | Locked for open orders / in-flight takes | No (cancel/release first) |
| **claimable** | Maker proceeds (lazy claim) | After `claimToFree` |

**Solvency invariant (tested continuously in Foundry):**

```text
ERC20.balanceOf(vault) == Σ user free+reserved+claimable + protocolFees
```

---

## Order book controls

| Control | Purpose |
|---------|---------|
| Lot size | Prevent dust spam |
| Min notional | Prevent griefing micro-orders |
| Max open orders / user | 32 default |
| Max open orders / market | 50,000 hard cap |
| Max levels per match | Gas bound (default 5) |
| Self-trade prevention | Skip own resting orders |
| Matching pause | Stop new matches without stranding claims |

---

## Role matrix (production)

| Role | Powers | Recommendation |
|------|--------|----------------|
| DEFAULT_ADMIN | Grant roles, hooks | Multisig + timelock |
| PAUSER | Pause deposits/withdrawals/claim | Monitored ops key |
| MARKET_ADMIN | Token allowlist, TVL, create markets | Multisig |
| MARKET_OPERATOR | OrderBook reserve/settle only | Contract addresses only |
| FEE_ADMIN / FEE_CLAIMER | Fee schedule, pull protocol fees | Multisig treasury path |

**Never** grant MARKET_OPERATOR to EOAs in production.

---

## Threat model (summary)

| Threat | Severity | Mitigation |
|--------|----------|------------|
| API steals funds | Critical | Cannot — no keys; prepare-only |
| Compromised admin key | Critical | Multisig, timelock, pause, TVL caps |
| Vault accounting bug | Critical | Invariants, audits, caps |
| Book spam / griefing | High | Caps, min notional, lot size |
| Fake social claims | High | Verification tiers; green badge only on finalized chain data |
| Copy toxic flow (future) | High | StrategyPool O(1), risk labels, maker-fill defaults |
| MEV on public CLOB | Medium | Slippage, IOC, education; private relay later for copy |
| Phishing marketing site | Medium | HTTPS, clear domains, never ask for seed phrases |

Full design detail lives in the system design document and governance ops docs.

---

## What we audit before mainnet

- AssetVault settle/claim/withdraw paths  
- OrderBook match/cancel/reserve accounting  
- FeeRouter fee math and withdraw  
- MarketFactory privilege boundaries  
- Access control configuration at deploy  

Until then: **testnet and capped TVL only**.

---

## Operational security

| Practice | Status |
|----------|--------|
| Foundry unit + invariant suites | Required in CI |
| `scripts/e2e-revenue.sh` | Automated revenue path |
| Pause drills | Required before public beta |
| Solvency monitoring | Launch requirement |
| Incident runbooks | Documented under ops docs |

---

## Responsible disclosure

Report vulnerabilities to **{{< param email >}}** with:

- Affected contract/API surface  
- Reproduction steps  
- Impact assessment  

Do not attempt mainnet theft or public zero-days without coordination.

---

## User checklist

- [ ] Verify you are on the correct chain ID  
- [ ] Never paste seed phrases into SocialTrader  
- [ ] Confirm calldata destination addresses against published deployments  
- [ ] Start with small sizes under TVL caps  
- [ ] Understand maker claim flow after providing liquidity  

---

## Related reading

- [Architecture](/docs/architecture/)  
- [Governance & ops](/docs/governance/)  
- [Deploy checklist](/docs/deploy/)  
- [Ship readiness](/docs/ship-ready/)  
