UPDATE deployments SET status = 'failed' WHERE status = 'unready';
ALTER TABLE deployments DROP CONSTRAINT IF EXISTS deployments_status_check;
ALTER TABLE deployments ADD CONSTRAINT deployments_status_check
    CHECK (status IN ('pending', 'deploying', 'running', 'failed', 'stopped'));

UPDATE workload_replicas SET status = 'failed' WHERE status = 'unready';
ALTER TABLE workload_replicas DROP CONSTRAINT IF EXISTS workload_replicas_status_check;
ALTER TABLE workload_replicas ADD CONSTRAINT workload_replicas_status_check
    CHECK (status IN ('pending', 'building', 'deploying', 'running', 'stopped', 'failed', 'deleting'));

UPDATE workloads SET status = 'failed' WHERE status = 'unready';
ALTER TABLE workloads DROP CONSTRAINT IF EXISTS workloads_status_check;
ALTER TABLE workloads ADD CONSTRAINT workloads_status_check
    CHECK (status IN ('pending', 'building', 'deploying', 'running', 'stopped', 'failed', 'deleting'));
