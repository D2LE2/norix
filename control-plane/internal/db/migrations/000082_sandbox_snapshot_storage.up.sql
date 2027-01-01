-- Copies of sandboxes outside of their node, and in more than one (#427, #428).
ALTER TABLE sandbox_snapshots
    ALTER COLUMN node_id DROP NOT NULL,
    DROP CONSTRAINT sandbox_snapshots_node_id_fkey,
    ADD CONSTRAINT sandbox_snapshots_node_id_fkey FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE SET NULL,
    -- Its file in the S3 of the organization, or empty. The destination is NULL for the one of the settings.
    ADD COLUMN stored_key TEXT NOT NULL DEFAULT '',
    ADD COLUMN stored_in UUID,
    ADD COLUMN stored_bytes BIGINT NOT NULL DEFAULT 0,
    -- The key of the file. Each copy has its own, encrypted with the one of the panel.
    ADD COLUMN stored_secret BYTEA,
    ADD COLUMN stored_nonce BYTEA;

-- The nodes that have a copy, or are getting it.
CREATE TABLE sandbox_snapshot_nodes (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    snapshot_id UUID NOT NULL REFERENCES sandbox_snapshots(id) ON DELETE CASCADE,
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    ready BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (snapshot_id, node_id)
);
INSERT INTO sandbox_snapshot_nodes (organization_id, snapshot_id, node_id, ready)
    SELECT organization_id, id, node_id, TRUE FROM sandbox_snapshots WHERE state = 'ready';
ALTER TABLE sandbox_snapshot_nodes ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_snapshot_nodes FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_snapshot_nodes_tenant_policy ON sandbox_snapshot_nodes
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_snapshot_nodes TO norix_app;

-- Files of copies that do not exist any more. The panel deletes them, and tries again when S3 does not answer.
CREATE TABLE sandbox_stored_gone (
    id BIGSERIAL PRIMARY KEY,
    organization_id UUID NOT NULL,
    stored_key TEXT NOT NULL,
    stored_in UUID
);
ALTER TABLE sandbox_stored_gone ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_stored_gone FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_stored_gone_tenant_policy ON sandbox_stored_gone
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, DELETE ON sandbox_stored_gone TO norix_app;
GRANT USAGE ON SEQUENCE sandbox_stored_gone_id_seq TO norix_app;
CREATE FUNCTION sandbox_stored_gone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO sandbox_stored_gone (organization_id, stored_key, stored_in) VALUES (OLD.organization_id, OLD.stored_key, OLD.stored_in);
    RETURN NULL;
END $$;
CREATE TRIGGER sandbox_stored_gone AFTER DELETE ON sandbox_snapshots FOR EACH ROW WHEN (OLD.stored_key <> '') EXECUTE FUNCTION sandbox_stored_gone();

ALTER TABLE sandbox_templates
    -- Also outside of its node, so other nodes can start from it.
    ADD COLUMN outside BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN used_at TIMESTAMPTZ;
