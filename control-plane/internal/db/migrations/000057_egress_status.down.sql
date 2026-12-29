ALTER TABLE nodes
    DROP COLUMN IF EXISTS egress_status,
    DROP COLUMN IF EXISTS egress_error;
