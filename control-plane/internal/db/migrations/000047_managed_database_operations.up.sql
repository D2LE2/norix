-- Backups and restores of managed databases run on the node of the database (#511).
CREATE TABLE IF NOT EXISTS managed_database_operations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    database_id UUID NOT NULL REFERENCES managed_databases(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('backup', 'restore')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'done', 'failed')),
    -- For a restore, the backup it reads.
    backup_id UUID REFERENCES managed_database_operations(id) ON DELETE CASCADE,
    node_id UUID REFERENCES nodes(id) ON DELETE SET NULL,
    file TEXT NOT NULL,
    remote BOOLEAN NOT NULL DEFAULT FALSE,
    size_bytes BIGINT NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);

-- One operation at a time for each database.
CREATE UNIQUE INDEX IF NOT EXISTS managed_database_operations_active_idx
    ON managed_database_operations (database_id) WHERE status IN ('pending', 'running');
CREATE INDEX IF NOT EXISTS managed_database_operations_history_idx
    ON managed_database_operations (database_id, created_at DESC);

ALTER TABLE managed_database_operations ENABLE ROW LEVEL SECURITY;
ALTER TABLE managed_database_operations FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS managed_database_operations_tenant_policy ON managed_database_operations;
CREATE POLICY managed_database_operations_tenant_policy ON managed_database_operations USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON managed_database_operations TO norix_app;

-- Earlier backups could be placeholders without data, so their date proves nothing. The owner of
-- the table is not always a superuser, and FORCE would hide every row from this UPDATE.
ALTER TABLE managed_databases NO FORCE ROW LEVEL SECURITY;
UPDATE managed_databases SET last_backup_at = NULL WHERE last_backup_at IS NOT NULL;
UPDATE managed_databases SET status = 'ready' WHERE status IN ('backing_up', 'restoring');
ALTER TABLE managed_databases FORCE ROW LEVEL SECURITY;
