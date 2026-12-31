-- Files that stay when their sandbox ends (#404).
CREATE TABLE sandbox_volumes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    -- microvm, or container, which is for gVisor too. A volume is never for both.
    tier TEXT NOT NULL CHECK (tier IN ('microvm', 'container')),
    size_mb INTEGER NOT NULL,
    state TEXT NOT NULL DEFAULT 'creating' CHECK (state IN ('creating', 'ready', 'deleting')),
    -- While it is being made: the volume that it copies.
    from_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, name)
);
CREATE INDEX sandbox_volumes_node_idx ON sandbox_volumes (node_id);
ALTER TABLE sandbox_volumes ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_volumes FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_volumes_tenant_policy ON sandbox_volumes
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_volumes TO norix_app;

-- [{"id", "name", "path"}]. A sandbox has them until it is destroyed or its time ends.
ALTER TABLE sandboxes ADD COLUMN volumes JSONB NOT NULL DEFAULT '[]'::jsonb;
