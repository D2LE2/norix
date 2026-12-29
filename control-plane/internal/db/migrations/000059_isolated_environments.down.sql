-- Fails if two environments of a project have the same name: rename one first.
ALTER TABLE managed_databases DROP CONSTRAINT IF EXISTS managed_databases_environment_id_name_key;
ALTER TABLE managed_databases ADD CONSTRAINT managed_databases_organization_id_project_id_name_key UNIQUE (organization_id, project_id, name);
ALTER TABLE managed_databases DROP COLUMN environment_id;
ALTER TABLE workloads DROP CONSTRAINT IF EXISTS workloads_environment_id_name_key;
ALTER TABLE workloads ADD CONSTRAINT workloads_organization_id_project_id_name_key UNIQUE (organization_id, project_id, name);
ALTER TABLE environments DROP COLUMN isolated;
