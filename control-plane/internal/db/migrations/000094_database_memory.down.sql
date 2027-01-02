ALTER TABLE managed_databases DROP COLUMN memory_limit_mb;
DELETE FROM usage_quarters WHERE kind = 'database';
ALTER TABLE usage_quarters DROP CONSTRAINT usage_quarters_kind_check;
ALTER TABLE usage_quarters ADD CONSTRAINT usage_quarters_kind_check CHECK (kind IN ('node', 'app'));
