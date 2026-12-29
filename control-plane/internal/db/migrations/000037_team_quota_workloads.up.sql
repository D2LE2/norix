-- #56: per-team workload and replica caps (0 = unlimited).
ALTER TABLE team_quotas
    ADD COLUMN IF NOT EXISTS max_workloads INTEGER NOT NULL DEFAULT 0 CHECK (max_workloads >= 0),
    ADD COLUMN IF NOT EXISTS max_replicas INTEGER NOT NULL DEFAULT 0 CHECK (max_replicas >= 0);
