-- A live copy of a PostgreSQL database on another node (#738).
-- Empty: the volume that is named after the database.
ALTER TABLE managed_databases ADD COLUMN volume_name TEXT NOT NULL DEFAULT '';
-- Grows each time that a node changes what it has to be: an order from before is not good anymore.
ALTER TABLE managed_databases ADD COLUMN role_generation BIGINT NOT NULL DEFAULT 0;

CREATE TABLE managed_database_replicas (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    database_id UUID NOT NULL REFERENCES managed_databases(id) ON DELETE CASCADE,
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    -- old_primary: the replica took its place. Its node must never start it again.
    status TEXT NOT NULL DEFAULT 'creating' CHECK (status IN ('creating', 'ready', 'failed', 'stopping_primary', 'promoting', 'removing', 'old_primary')),
    volume_name TEXT NOT NULL,
    -- Where the primary listens for the replica, in the private network.
    port INT NOT NULL DEFAULT 0,
    secret_ciphertext BYTEA,
    secret_nonce BYTEA,
    last_error TEXT NOT NULL DEFAULT '',
    connected BOOLEAN NOT NULL DEFAULT FALSE,
    -- The last measure of the primary, and a moment that is surely before it: the report that came earlier.
    taken_at BIGINT NOT NULL DEFAULT 0,
    reported_at TIMESTAMPTZ,
    primary_lsn BIGINT NOT NULL DEFAULT 0,
    primary_lsn_at TIMESTAMPTZ,
    behind_bytes BIGINT NOT NULL DEFAULT 0,
    -- What was written until this moment is in the replica.
    safe_until TIMESTAMPTZ,
    -- The person said that the primary is lost: do not wait for its last data.
    forced BOOLEAN NOT NULL DEFAULT FALSE,
    required_lsn BIGINT NOT NULL DEFAULT 0,
    -- Removed while it took the place of the primary: it may already accept data. Until its node says that it
    -- stopped, the primary does not start.
    holds_primary BOOLEAN NOT NULL DEFAULT FALSE,
    stopped BOOLEAN NOT NULL DEFAULT FALSE,
    apps_pending BOOLEAN NOT NULL DEFAULT FALSE,
    alerted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX managed_database_replicas_active_idx ON managed_database_replicas (database_id) WHERE status NOT IN ('removing', 'old_primary');
CREATE UNIQUE INDEX managed_database_replicas_node_idx ON managed_database_replicas (database_id, node_id);
CREATE INDEX managed_database_replicas_by_node_idx ON managed_database_replicas (node_id);
ALTER TABLE managed_database_replicas ENABLE ROW LEVEL SECURITY;
ALTER TABLE managed_database_replicas FORCE ROW LEVEL SECURITY;
CREATE POLICY managed_database_replicas_tenant_policy ON managed_database_replicas USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON managed_database_replicas TO norix_app;

-- The destinations that hear about every failure hear about this one too.
UPDATE notification_channels SET events = events || '["replica.late"]'::jsonb
WHERE events ?& ARRAY['deploy.failed', 'node.down', 'backup.failed', 'job.failed', 'node.disk_low', 'export.late'] AND NOT events ? 'replica.late';
