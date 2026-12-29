UPDATE volume_operations SET status = 'failed', error = 'interrupted', finished_at = NOW() WHERE status IN ('waiting', 'pending', 'running');
DROP INDEX volume_operations_active_idx;
CREATE UNIQUE INDEX volume_operations_active_idx ON volume_operations (workload_id) WHERE status IN ('pending', 'running');
ALTER TABLE volume_operations DROP COLUMN start_after, DROP COLUMN safety_id, DROP COLUMN destination_id;
ALTER TABLE volume_operations DROP CONSTRAINT volume_operations_status_check;
ALTER TABLE volume_operations ADD CONSTRAINT volume_operations_status_check
    CHECK (status IN ('pending', 'running', 'done', 'failed', 'deleting'));
ALTER TABLE managed_database_operations DROP COLUMN destination_id;
ALTER TABLE backups DROP COLUMN remote, DROP COLUMN destination_id;
DROP TABLE backup_destinations;
