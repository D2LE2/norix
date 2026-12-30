-- A Compose app belongs to an environment (#658). The ones that exist go to Production, which has the
-- network where they already are, so nothing is cut.
ALTER TABLE compose_stacks ADD COLUMN environment_id UUID REFERENCES environments(id) ON DELETE RESTRICT;
UPDATE compose_stacks s SET environment_id = (
    SELECT e.id FROM environments e WHERE e.project_id = s.project_id
    ORDER BY e.isolated, e.slug <> 'production', e.created_at, e.id LIMIT 1);
ALTER TABLE compose_stacks ALTER COLUMN environment_id SET NOT NULL;
ALTER TABLE compose_stacks DROP CONSTRAINT IF EXISTS compose_stacks_project_id_name_key;
ALTER TABLE compose_stacks ADD CONSTRAINT compose_stacks_environment_id_name_key UNIQUE (environment_id, name);
