UPDATE sandboxes SET state = 'stopping' WHERE state IN ('pausing', 'paused');
ALTER TABLE sandboxes DROP CONSTRAINT sandboxes_state_check;
ALTER TABLE sandboxes
    ADD CONSTRAINT sandboxes_state_check
        CHECK (state IN ('creating', 'running', 'paused', 'stopping', 'stopped', 'failed', 'expired', 'deleted')),
    DROP COLUMN snapshot_id,
    DROP COLUMN idle_action;
DROP TABLE sandbox_snapshots;
