-- Where the container of a replica may still run after the replica left the node (#501).
-- The row goes away when that node confirms that it removed the container.
CREATE TABLE IF NOT EXISTS replica_leftovers (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    workload_id UUID NOT NULL REFERENCES workloads(id) ON DELETE CASCADE,
    -- Without a foreign key: scaling down deletes the replica.
    replica_id UUID NOT NULL,
    -- Removing the node from Norix releases what is pending there.
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    host_port INTEGER NOT NULL DEFAULT 0,
    generation BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (replica_id, node_id)
);
CREATE INDEX IF NOT EXISTS replica_leftovers_node_idx ON replica_leftovers (node_id);
CREATE INDEX IF NOT EXISTS replica_leftovers_workload_idx ON replica_leftovers (workload_id);

ALTER TABLE replica_leftovers ENABLE ROW LEVEL SECURITY;
ALTER TABLE replica_leftovers FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS replica_leftovers_tenant_policy ON replica_leftovers;
CREATE POLICY replica_leftovers_tenant_policy ON replica_leftovers USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON replica_leftovers TO norix_app;
