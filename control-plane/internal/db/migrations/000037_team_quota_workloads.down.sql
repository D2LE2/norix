ALTER TABLE team_quotas
    DROP COLUMN IF EXISTS max_workloads,
    DROP COLUMN IF EXISTS max_replicas;
