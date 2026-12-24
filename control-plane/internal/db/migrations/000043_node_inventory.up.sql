-- #315: version of the last container inventory accepted from each node, so a late heartbeat
-- cannot overwrite a newer view. Existing table grants and RLS on nodes already cover these.
ALTER TABLE nodes
    ADD COLUMN IF NOT EXISTS inventory_boot_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS inventory_sequence BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS inventory_retired_boots TEXT[] NOT NULL DEFAULT '{}';

COMMENT ON COLUMN nodes.inventory_boot_id IS 'Agent process that sent the last accepted inventory';
COMMENT ON COLUMN nodes.inventory_sequence IS 'Last accepted inventory sequence within inventory_boot_id';
COMMENT ON COLUMN nodes.inventory_retired_boots IS 'Recent boot ids replaced by a newer agent process; their late inventories are dropped';
