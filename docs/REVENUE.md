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

## Future

| Stream | Phase |
|--------|-------|
| Creator / copy fee | L3 StrategyPool HWM |
| Referral share | L4 |
| FeeM gas rebate | Register early; ops L4 |

## Proof

`bash scripts/e2e-revenue.sh` asserts `protocolFees > 0` and withdraw path.
