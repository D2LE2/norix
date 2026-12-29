-- The place outside of the nodes where the backups go, chosen in the panel (#484). A change of bucket makes
-- another row, and the one before stays: the backups that are there can still be restored and deleted.
CREATE TABLE backup_destinations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    service TEXT NOT NULL CHECK (service IN ('r2', 's3', 'b2', 'other')),
    endpoint TEXT NOT NULL,
    region TEXT NOT NULL,
    bucket TEXT NOT NULL,
    access_key_id TEXT NOT NULL,
    secret_ciphertext BYTEA NOT NULL,
    secret_nonce BYTEA NOT NULL,
    current BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, endpoint, bucket)
);
CREATE UNIQUE INDEX backup_destinations_current ON backup_destinations (organization_id) WHERE current;

ALTER TABLE backup_destinations ENABLE ROW LEVEL SECURITY;
ALTER TABLE backup_destinations FORCE ROW LEVEL SECURITY;
CREATE POLICY backup_destinations_tenant_policy ON backup_destinations USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON backup_destinations TO norix_app;

-- Where the file of a remote backup is. NULL: the destination of the NORIX_BACKUP_S3_ settings.
ALTER TABLE volume_operations ADD COLUMN destination_id UUID REFERENCES backup_destinations(id);
ALTER TABLE managed_database_operations ADD COLUMN destination_id UUID REFERENCES backup_destinations(id);
-- Without a reference: restoring the panel brings back the destinations of that day, and keeps this list.
ALTER TABLE backups ADD COLUMN remote BOOLEAN NOT NULL DEFAULT FALSE, ADD COLUMN destination_id UUID;

-- A restore in its place (#484): the app stops ('waiting'), its data is saved, and then it is replaced.
ALTER TABLE volume_operations DROP CONSTRAINT volume_operations_status_check;
ALTER TABLE volume_operations ADD CONSTRAINT volume_operations_status_check
    CHECK (status IN ('waiting', 'pending', 'running', 'done', 'failed', 'deleting'));
ALTER TABLE volume_operations
    ADD COLUMN start_after BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN safety_id UUID REFERENCES volume_operations(id) ON DELETE SET NULL;

-- The backups of several volumes of an app can run at once. A restore is always alone: the code checks it.
DROP INDEX volume_operations_active_idx;
CREATE UNIQUE INDEX volume_operations_active_idx ON volume_operations (workload_id, volume) WHERE status IN ('pending', 'running');
