DELETE FROM usage_quarters WHERE kind = 'compose';
ALTER TABLE usage_quarters DROP CONSTRAINT usage_quarters_kind_check;
ALTER TABLE usage_quarters ADD CONSTRAINT usage_quarters_kind_check CHECK (kind IN ('node', 'app', 'database'));
DELETE FROM usage_samples WHERE stack_id IS NOT NULL;
ALTER TABLE usage_samples DROP CONSTRAINT usage_samples_check;
ALTER TABLE usage_samples DROP COLUMN stack_id, DROP COLUMN service;
ALTER TABLE usage_samples ADD CONSTRAINT usage_samples_check CHECK ((workload_id IS NULL) <> (database_id IS NULL));
