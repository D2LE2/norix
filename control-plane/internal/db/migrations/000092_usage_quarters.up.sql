-- What each node and each app used, for seven days (#821): one row for each quarter of an hour. The samples
-- that it comes from stay two hours.
CREATE TABLE usage_quarters (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('node', 'app')),
    -- Without a foreign key: what was deleted goes with its seven days, and nobody sees it.
    resource_id UUID NOT NULL,
    replica_index INT NOT NULL,
    at TIMESTAMPTZ NOT NULL,
    samples INT NOT NULL,
    cpu_avg REAL NOT NULL,
    cpu_max REAL NOT NULL,
    cpu_max_at TIMESTAMPTZ NOT NULL,
    memory_avg BIGINT NOT NULL,
    memory_max BIGINT NOT NULL,
    memory_max_at TIMESTAMPTZ NOT NULL,
    -- Of the app, or the memory of the node. 0: without a limit.
    memory_limit BIGINT NOT NULL,
    PRIMARY KEY (organization_id, kind, resource_id, replica_index, at)
);

ALTER TABLE usage_quarters ENABLE ROW LEVEL SECURITY;
ALTER TABLE usage_quarters FORCE ROW LEVEL SECURITY;
CREATE POLICY usage_quarters_tenant_policy ON usage_quarters USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON usage_quarters TO norix_app;
