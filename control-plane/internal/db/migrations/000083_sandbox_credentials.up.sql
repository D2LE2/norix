-- Keys that the node adds to the calls of a sandbox, that never has them (#435).
ALTER TABLE sandboxes
    -- [{"host", "header", "allow"}]
    ADD COLUMN credentials JSONB NOT NULL DEFAULT '[]'::jsonb,
    -- Encrypted, by host.
    ADD COLUMN credential_values JSONB NOT NULL DEFAULT '{}'::jsonb;
