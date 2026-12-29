-- #223: project environments; workloads belong to an environment within a project.

CREATE TABLE IF NOT EXISTS environments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    slug TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, slug)
);

CREATE INDEX IF NOT EXISTS environments_project_idx ON environments (project_id);

-- Default production environment for every existing project.
INSERT INTO environments (organization_id, project_id, name, slug)
SELECT p.organization_id, p.id, 'Production', 'production'
FROM projects p
WHERE NOT EXISTS (
    SELECT 1 FROM environments e WHERE e.project_id = p.id AND e.slug = 'production'
);

ALTER TABLE workloads
    ADD COLUMN IF NOT EXISTS environment_id UUID REFERENCES environments(id) ON DELETE RESTRICT;

UPDATE workloads w
SET environment_id = e.id
FROM environments e
WHERE e.project_id = w.project_id
  AND e.slug = 'production'
  AND w.environment_id IS NULL;

ALTER TABLE workloads
    ALTER COLUMN environment_id SET NOT NULL;

CREATE INDEX IF NOT EXISTS workloads_environment_idx ON workloads (environment_id);

ALTER TABLE environments ENABLE ROW LEVEL SECURITY;
ALTER TABLE environments FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS environments_tenant_policy ON environments;
CREATE POLICY environments_tenant_policy ON environments USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);

GRANT SELECT, INSERT, UPDATE, DELETE ON environments TO norix_app;