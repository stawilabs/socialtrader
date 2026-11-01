# Platform integration: the chat application

SocialTrader reuses the `stawilabs/chat` application the same way the Stawi finance product does: a domain module inside the chat fork, a server-side binding between a room and a domain object, a durable membership fact, and service-posted cards. The chat fork lives on branch `feat/socialtrader` of `stawilabs/chat` (worktree `chat-socialtrader`).

## Flows

```
chat default service ──fact: chat.room.event.published (domain=socialtrader, group_id=pool)──► socialtrader service
chat default service ◄──ChatService.SendEvent as service principal (pool cards)────────────── socialtrader service
```

1. **Binding.** A room owner sets `socialtrader.pool_id` when creating or updating a group room. The chat service calls the socialtrader `PoolService.GetPool` and `LinkService.GetLinkedWallet`, requires the caller's linked wallet to equal the pool leader, and only then writes a row in `socialtrader_room_bindings`. The row, never the metadata, is the source of truth; ownership is enforced in the write itself, and clearing the key unbinds (leader only).
2. **Facts.** Member added or removed in a bound room publishes `chat.room.event.published` with `domain: socialtrader` and `group_id` = pool address. The socialtrader service consumes it idempotently by `event_id`, drops facts whose room is not the pool's verified `RoomRef`, and posts a join or leave prompt to that room.
3. **Cards.** Cards are JSON-format text messages with a `socialtrader` discriminator (`pool_join_prompt`, `pool_leave_prompt`, `pool_nav`, `pool_fill`). The chat server refuses such bodies from members and stamps service-posted events; the app renders a card only when it was posted by the service and names the room's bound pool. Room cards never carry a member's holdings; the app fetches the viewer's own position through the authenticated API.
4. **Pool creation.** `PoolService.CreatePool` verifies through the chat service that the caller is owner or admin of the room, then signs `PoolFactory.createPool` with the service's pool-creator key (the only key it holds; it can create pools and nothing else) and marks the pool `RoomVerified`.
5. **Wallet link.** The app links a wallet to the profile with an EIP-4361 message bound to the profile id and a single-use nonce.

## Chat fork surface

Backend: `service/socialtrader/` (clients), `business/socialtrader_rooms.go` (`WithSocialTrader` option, binding validation), `events/room_event_published.go` (second domain), `stawi_service_cards.go` (pool-card permission and binding check), OPL permits `socialtrader_card_post`, `socialtrader_room_bind`.

Flutter: `ui/lib/features/socialtrader/` with the join sheet (once per room, zero shares only, explicit tap to sign), leave sheet, pool header chip, pool tab, leader sheet, trading settings (wallet link, default commitment), and card bubbles; plug points in the room screen, timeline, detail panel, router and event codec.

Config in the chat service: `SOCIALTRADER_SERVICE_URI`, its workload API target path, and the existing `QUEUE_ROOM_EVENT_PUBLISHED_*` queue. Config in the socialtrader service: `CHAT_SERVICE_URI`, `QUEUE_CHAT_ROOM_EVENTS_*`.

## Known gaps

- Protos are vendored into both repos; a BSR push (`buf.build/stawi/socialtrader`) should replace that.
- Mobile signing in the chat app is a read-only stub until WalletConnect is wired.
- Fills shown in the chat Pool tab come from service-posted fill cards; a fills RPC is a follow-up.
