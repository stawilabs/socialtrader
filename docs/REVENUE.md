# Revenue

## Protocol trading fees (live)

| Fee | Default | Cap | Who pays |
|-----|---------|-----|----------|
| Taker | 10 bps (0.10%) of quote notional | 30 bps | **Taker** (buy: paid on top of notional; sell: deducted from proceeds) |
| Maker | 0 bps | 10 bps | Reduces maker quote proceeds on buys; included in sell-side quote deduction |

### Buy fill (taker is buyer)

1. Taker reserves `quoteNotional + takerFee`.
2. Maker receives `quoteNotional - makerFee` in **claimable**.
3. Protocol accrues `takerFee + makerFee` in vault `protocolFees[quote]`.

### Sell fill (taker is seller)

1. Maker’s bid reserves `quoteNotional`.
2. Taker receives `quoteNotional - takerFee - makerFee` in **free**.
3. Protocol accrues fees as above.

## Withdraw treasury

`FeeRouter.withdrawProtocolFees(token, amount)` pulls from vault (FEE_CLAIMER) to configured treasury.

```bash
cast send $FEEROUTER "withdrawProtocolFees(address,uint256)" $USDC $AMOUNT \
  --private-key $ADMIN_KEY --rpc-url $RPC_URL
```

## Pool performance fee (StrategyPool)

Each group pool charges a leader performance fee of at most 20% (`performanceFeeBps` ≤ 2000, set at
creation, lowerable by governance once live). It applies only to NAV per share above the pool's
high-water mark and is taken on each redeem: `fee = (navPerShare - hwm) * sharesRedeemed * feeBps / 1e4`
in quote, paid to the leader's wallet, after which the HWM rises to the current NAV per share. The fee
never mints shares, so NAV per share is unchanged for remaining members. Protocol taker fees still accrue
on every pool trade because the pool is the taker on the book. The protocol takes no cut of the
performance fee in this release.

## Future

| Stream | Phase |
|--------|-------|
| Protocol share of pool performance fee | After pools are live |
| Referral share | L4 |
| FeeM gas rebate | Register early; ops L4 |

## Proof

`bash scripts/e2e-revenue.sh` asserts `protocolFees > 0` and withdraw path.
