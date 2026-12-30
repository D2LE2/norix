-- Backups and restores of the volumes of the apps, by hand and automatic (#484).
CREATE TABLE volume_operations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    workload_id UUID NOT NULL REFERENCES workloads(id) ON DELETE CASCADE,
    volume TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('backup', 'restore')),
    -- 'deleting': its file still has to go from the node or from S3.
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'done', 'failed', 'deleting')),
    -- For a restore, the backup it reads.
    backup_id UUID REFERENCES volume_operations(id) ON DELETE SET NULL,
    node_id UUID REFERENCES nodes(id) ON DELETE SET NULL,
    file TEXT NOT NULL DEFAULT '',
    remote BOOLEAN NOT NULL DEFAULT FALSE,
    scheduled BOOLEAN NOT NULL DEFAULT FALSE,
    new_volume BOOLEAN NOT NULL DEFAULT FALSE,
    upload_id TEXT NOT NULL DEFAULT '',
    size_bytes BIGINT NOT NULL DEFAULT 0,
    sha256 TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    sent_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ
);
-- One operation at a time for each app.
CREATE UNIQUE INDEX volume_operations_active_idx ON volume_operations (workload_id) WHERE status IN ('pending', 'running');
CREATE INDEX volume_operations_history_idx ON volume_operations (workload_id, created_at DESC);
CREATE INDEX volume_operations_node_idx ON volume_operations (node_id) WHERE status IN ('pending', 'running', 'deleting');

CREATE TABLE volume_backup_plans (
    workload_id UUID NOT NULL REFERENCES workloads(id) ON DELETE CASCADE,
    volume TEXT NOT NULL,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    schedule TEXT NOT NULL DEFAULT '',
    keep INTEGER NOT NULL DEFAULT 7 CHECK (keep BETWEEN 1 AND 100),
    next_at TIMESTAMPTZ,
    PRIMARY KEY (workload_id, volume)
);
CREATE INDEX volume_backup_plans_next_idx ON volume_backup_plans (next_at) WHERE next_at IS NOT NULL;

ALTER TABLE volume_operations ENABLE ROW LEVEL SECURITY;
ALTER TABLE volume_operations FORCE ROW LEVEL SECURITY;
CREATE POLICY volume_operations_tenant_policy ON volume_operations USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
ALTER TABLE volume_backup_plans ENABLE ROW LEVEL SECURITY;
ALTER TABLE volume_backup_plans FORCE ROW LEVEL SECURITY;
CREATE POLICY volume_backup_plans_tenant_policy ON volume_backup_plans USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON volume_operations, volume_backup_plans TO norix_app;
