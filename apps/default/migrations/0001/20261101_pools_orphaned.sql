-- A pool orphaned by a reorg keeps its row (and its verified room binding)
-- but frees its room: the unique room_ref applies to served pools only.
DROP INDEX IF EXISTS idx_pools_room_ref_unique;
CREATE UNIQUE INDEX IF NOT EXISTS idx_pools_room_ref_unique ON pools (room_ref)
  WHERE room_ref <> '' AND deleted_at IS NULL AND orphaned = false;
