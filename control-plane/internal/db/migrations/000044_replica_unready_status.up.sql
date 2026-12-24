-- #293: the control plane stores status 'unready' when a readiness probe fails, but the check
-- did not allow it. The whole report of the node was rolled back, including delete acks.
ALTER TABLE workloads DROP CONSTRAINT IF EXISTS workloads_status_check;
ALTER TABLE workloads ADD CONSTRAINT workloads_status_check
    CHECK (status IN ('pending', 'building', 'deploying', 'running', 'unready', 'stopped', 'failed', 'deleting'));

ALTER TABLE workload_replicas DROP CONSTRAINT IF EXISTS workload_replicas_status_check;
ALTER TABLE workload_replicas ADD CONSTRAINT workload_replicas_status_check
    CHECK (status IN ('pending', 'building', 'deploying', 'running', 'unready', 'stopped', 'failed', 'deleting'));

-- 'unready' also reaches the last deployment of the workload.
ALTER TABLE deployments DROP CONSTRAINT IF EXISTS deployments_status_check;
ALTER TABLE deployments ADD CONSTRAINT deployments_status_check
    CHECK (status IN ('pending', 'deploying', 'running', 'unready', 'failed', 'stopped'));
