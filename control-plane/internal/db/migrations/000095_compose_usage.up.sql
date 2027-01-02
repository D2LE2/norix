-- What each service of a Compose app uses (#833). The rows of one heartbeat have the same time, so the app is the
-- sum of the rows of each moment.
ALTER TABLE usage_samples ADD COLUMN stack_id UUID REFERENCES compose_stacks(id) ON DELETE CASCADE;
ALTER TABLE usage_samples ADD COLUMN service TEXT;
ALTER TABLE usage_samples DROP CONSTRAINT usage_samples_check;
ALTER TABLE usage_samples ADD CONSTRAINT usage_samples_check CHECK (num_nonnulls(workload_id, database_id, stack_id) = 1 AND (stack_id IS NULL) = (service IS NULL));
CREATE INDEX usage_samples_stack_idx ON usage_samples (stack_id, ts) WHERE stack_id IS NOT NULL;
ALTER TABLE usage_quarters DROP CONSTRAINT usage_quarters_kind_check;
ALTER TABLE usage_quarters ADD CONSTRAINT usage_quarters_kind_check CHECK (kind IN ('node', 'app', 'database', 'compose'));
