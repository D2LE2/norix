ALTER TABLE managed_databases ADD COLUMN memory_limit_mb BIGINT NOT NULL DEFAULT 0 CHECK (memory_limit_mb >= 0); -- 0: without a limit (#832)
-- The databases are in the list of the metrics too.
ALTER TABLE usage_quarters DROP CONSTRAINT usage_quarters_kind_check;
ALTER TABLE usage_quarters ADD CONSTRAINT usage_quarters_kind_check CHECK (kind IN ('node', 'app', 'database'));
