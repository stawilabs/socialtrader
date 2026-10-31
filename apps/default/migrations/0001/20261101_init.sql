-- Tables and their declared indexes come from GORM AutoMigrate (repository.Migrate).
-- This file adds the query-shaped indexes the indexer and card poster lean on.
CREATE INDEX IF NOT EXISTS idx_pool_events_pool_kind ON pool_events (pool_address, kind, block DESC);
CREATE INDEX IF NOT EXISTS idx_fills_market_block ON fills (market_id, block DESC);
CREATE INDEX IF NOT EXISTS idx_pool_memberships_holders ON pool_memberships (pool_address) WHERE shares <> '0' AND shares <> '';
CREATE INDEX IF NOT EXISTS idx_chat_facts_unhandled ON chat_facts (received_at) WHERE handled = false;
CREATE UNIQUE INDEX IF NOT EXISTS idx_pools_room_ref_unique ON pools (room_ref) WHERE room_ref <> '' AND deleted_at IS NULL;
