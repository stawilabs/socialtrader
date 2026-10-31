---
title: "Security-first revenue"
description: "How SocialTrader earns via transparent taker fees without compromising non-custodial design."
date: 2026-07-10
author: "SocialTrader Team"
tags: ["revenue", "security"]
---

Protocols that need to steal float to survive eventually do. SocialTrader’s LP-1.0 revenue path is deliberately boring:

1. Taker pays **10 bps** (configurable, hard-capped on-chain) of quote notional.  
2. Fees accrue in `AssetVault.protocolFees`.  
3. FeeRouter withdraws to a configured treasury.  

No rehypothecation. No hidden spread. No “insurance fund” mystery meat in spot LP-1.0.

## Why this aligns incentives

- Makers can provide liquidity with **0 default maker fee**  
- Protocol scales with real volume  
- Creators later earn on **follower profit**, not losses (StrategyPool roadmap)  

## What we refuse

- Custodial off-chain matching for “speed”  
- Uncapped TVL pre-audit  
- Social proof without settlement anchors  

Revenue is only valuable if the market still trusts the book next month.

Read more: [Revenue model](/docs/revenue/) · [Security](/security/).
