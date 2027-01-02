ALTER TABLE managed_databases ADD COLUMN memory_limit_mb BIGINT NOT NULL DEFAULT 0 CHECK (memory_limit_mb >= 0); -- 0: without a limit (#832)
