-- What each replica of an app and each managed database uses (#820). Its node sends it twice a minute.
CREATE TABLE usage_samples (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    -- One of the two.
    workload_id UUID REFERENCES workloads(id) ON DELETE CASCADE,
    database_id UUID REFERENCES managed_databases(id) ON DELETE CASCADE,
    replica_index INT NOT NULL DEFAULT 0,
    -- Of the whole node, from 0 to 100.
    cpu_percent REAL NOT NULL,
    memory_bytes BIGINT NOT NULL,
    -- 0: without a limit.
    memory_limit_bytes BIGINT NOT NULL,
    ts TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((workload_id IS NULL) <> (database_id IS NULL))
);
CREATE INDEX usage_samples_workload_idx ON usage_samples (workload_id, ts) WHERE workload_id IS NOT NULL;
CREATE INDEX usage_samples_database_idx ON usage_samples (database_id, ts) WHERE database_id IS NOT NULL;

ALTER TABLE usage_samples ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_samples FORCE ROW LEVEL SECURITY;
CREATE POLICY usage_samples_tenant_policy ON usage_samples USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON usage_samples TO norix_app;

-- An agent of a previous version does not send it, and the panel says so.
ALTER TABLE nodes ADD COLUMN app_usage BOOLEAN NOT NULL DEFAULT FALSE;
