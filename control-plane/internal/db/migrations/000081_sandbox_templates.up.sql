-- What sandboxes start with, made once (#424), and sandboxes that are ready before somebody asks (#402, #425).
CREATE TABLE sandbox_templates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    -- A version never changes. Another build makes another one.
    version INTEGER NOT NULL,
    state TEXT NOT NULL DEFAULT 'building' CHECK (state IN ('building', 'ready', 'failed')),
    message TEXT NOT NULL DEFAULT '',
    -- blank, python, node, go, or an image.
    base TEXT NOT NULL,
    steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    start_command TEXT NOT NULL DEFAULT '',
    ready_command TEXT NOT NULL DEFAULT '',
    log TEXT NOT NULL DEFAULT '',
    snapshot_id UUID REFERENCES sandbox_snapshots(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, name, version)
);
ALTER TABLE sandbox_templates ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_templates FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_templates_tenant_policy ON sandbox_templates
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_templates TO norix_app;

-- The copy of a template stays as long as it.
ALTER TABLE sandbox_snapshots ADD COLUMN for_template BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE sandbox_pools (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    -- As in the request: a name follows the last version of a template.
    template TEXT NOT NULL,
    isolation TEXT NOT NULL,
    cpu INTEGER NOT NULL,
    memory_mb INTEGER NOT NULL,
    disk_mb INTEGER NOT NULL,
    size INTEGER NOT NULL CHECK (size BETWEEN 1 AND 32),
    -- Why it has less than its size.
    message TEXT NOT NULL DEFAULT '',
    hits BIGINT NOT NULL DEFAULT 0,
    misses BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, template, isolation, cpu, memory_mb, disk_mb)
);
ALTER TABLE sandbox_pools ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_pools FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_pools_tenant_policy ON sandbox_pools
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_pools TO norix_app;

-- The pool or the template that it is for, and nobody else sees it. NULL: a sandbox of a person.
ALTER TABLE sandboxes ADD COLUMN prepared_for UUID;
CREATE INDEX sandboxes_prepared_idx ON sandboxes (prepared_for) WHERE prepared_for IS NOT NULL;
