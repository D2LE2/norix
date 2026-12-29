-- Each environment has its own names, databases and private network (#616).

-- The environments that exist share the network of the project, so nothing that works today is cut.
-- New ones are isolated. Production always has the network of the project.
ALTER TABLE environments ADD COLUMN isolated BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE environments ALTER COLUMN isolated SET DEFAULT TRUE;

ALTER TABLE workloads DROP CONSTRAINT IF EXISTS workloads_organization_id_project_id_name_key;
ALTER TABLE workloads ADD CONSTRAINT workloads_environment_id_name_key UNIQUE (environment_id, name);

INSERT INTO environments (organization_id, project_id, name, slug, isolated)
SELECT p.organization_id, p.id, 'Production', 'production', FALSE
FROM projects p
WHERE NOT EXISTS (SELECT 1 FROM environments e WHERE e.project_id = p.id);

ALTER TABLE managed_databases ADD COLUMN environment_id UUID REFERENCES environments(id) ON DELETE RESTRICT;
UPDATE managed_databases m SET environment_id = (
    SELECT e.id FROM environments e WHERE e.project_id = m.project_id
    ORDER BY e.slug <> 'production', e.created_at, e.id LIMIT 1);
ALTER TABLE managed_databases ALTER COLUMN environment_id SET NOT NULL;
ALTER TABLE managed_databases DROP CONSTRAINT IF EXISTS managed_databases_organization_id_project_id_name_key;
ALTER TABLE managed_databases ADD CONSTRAINT managed_databases_environment_id_name_key UNIQUE (environment_id, name);
