ALTER TABLE nodes
    DROP COLUMN IF EXISTS inventory_retired_boots,
    DROP COLUMN IF EXISTS inventory_sequence,
    DROP COLUMN IF EXISTS inventory_boot_id;
