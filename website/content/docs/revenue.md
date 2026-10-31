---
title: "Revenue"
description: "Fees and treasury operations"
---

# Revenue model & treasury ops

## How the protocol makes money (LP-1.0)

| Stream | Live now? | Mechanism |
|--------|-----------|-----------|
| **Taker trading fee** | **Yes** | Default **10 bps** of quote notional on every fill |
| Maker fee | Configurable (default 0) | FeeRouter per-market |
| Creator / copy fee | Phase L3 | StrategyPool profit share |
| Referrals | Phase L4 | FeeRouter split |
| Sonic FeeM | Optional | Register contracts; gas rebate |

## Fee path (verified in e2e)

```text
OrderBook match
  → AssetVault.settleFill (takerFee + makerFee)
  → vault.protocolFees[quote] += fees
  → FeeRouter.withdrawProtocolFees(token, amount)
  → ERC20 transfer to treasury
```

Treasury is set at FeeRouter deploy (`TREASURY` env).

## Operating for revenue

1. Seed order book liquidity (ops wallet).
2. Drive organic / agent volume (taker fee).
3. Periodically withdraw protocol fees:
   ```bash
   cast send $FEEROUTER "withdrawProtocolFees(address,uint256)" $USDC $AMOUNT \
     --private-key $FEE_ADMIN_KEY --rpc-url $RPC
   ```
4. Keep TVL caps until audit.
5. Register FeeM on Sonic when gas volume is meaningful.

## Unit economics (example)

| Volume (quote) | Fee 10 bps | Protocol revenue |
|----------------|------------|------------------|
| $10,000 | 0.10% | $10 |
| $1,000,000 | 0.10% | $1,000 |

On-chain fees are in token units (USDC 6 decimals).

## What e2e proves

`scripts/e2e-revenue.sh`:

- Deploy
- Two-sided trade
- `protocolFees > 0`
- Fee withdraw callable
- Agent prepare endpoints respond

## Mainnet gate

Do **not** raise TVL or market as “production revenue” until:

- [ ] External audit / contest of vault + order book
- [ ] Multisig admin + fee claimer
- [ ] Runbooks practiced (pause, divergence)
- [ ] Testnet soak with real users
