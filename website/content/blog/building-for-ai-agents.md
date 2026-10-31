---
title: "Building an exchange API that AI agents can actually use"
description: "Ambiguous REST kills agents. SocialTrader ships discovery, tools schemas, and prepare-only money flows."
date: 2026-07-08
author: "API Engineering"
tags: ["agents", "api", "product"]
---

Most trading APIs assume a human reading a 40-page PDF. Agents need something sharper:

- **One discovery document** (`GET /v1/agent`)  
- **Explicit tool schemas** (`GET /v1/agent/tools`)  
- **Ordered playbooks** with failure modes  
- **No custody** — prepare calldata, never collect keys  

## The prepare pattern

```text
Agent → POST /v1/agent/orders/prepare
     ← { to, data, chain_id, instructions }
User wallet → eth_sendTransaction
```

This is the same pattern that makes SocialTrader safe for humans: the server cannot move funds unilaterally.

## Price and units are documented, not implied

Every market advertises decimals, lot size, min notional, and a price hint. Agents that invent unit conventions will fail closed — better than silently wrong notional.

## What comes next

- Webhooks for fills  
- Session-bound agent API keys (rate-limited prepare only)  
- Simulated “dry run” match previews  

Until then, the agent surface is already enough to list markets, read books, and prepare limit/IOC/cancel safely.

Start here: [Agent API documentation](/docs/agent-api/).
