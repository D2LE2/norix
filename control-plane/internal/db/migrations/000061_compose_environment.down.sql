-- Fails if two environments of a project have a Compose app with the same name: delete one first.
ALTER TABLE compose_stacks DROP CONSTRAINT IF EXISTS compose_stacks_environment_id_name_key;
ALTER TABLE compose_stacks ADD CONSTRAINT compose_stacks_project_id_name_key UNIQUE (project_id, name);
ALTER TABLE compose_stacks DROP COLUMN environment_id;
