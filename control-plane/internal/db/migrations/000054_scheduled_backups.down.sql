ALTER TABLE notification_channels NO FORCE ROW LEVEL SECURITY;
UPDATE notification_channels SET events = events - 'backup.failed';
ALTER TABLE notification_channels FORCE ROW LEVEL SECURITY;

ALTER TABLE managed_database_operations NO FORCE ROW LEVEL SECURITY;
DELETE FROM managed_database_operations WHERE status = 'deleting';
ALTER TABLE managed_database_operations FORCE ROW LEVEL SECURITY;
ALTER TABLE managed_database_operations DROP CONSTRAINT IF EXISTS managed_database_operations_status_check;
ALTER TABLE managed_database_operations ADD CONSTRAINT managed_database_operations_status_check
    CHECK (status IN ('pending', 'running', 'done', 'failed'));
ALTER TABLE managed_database_operations DROP CONSTRAINT IF EXISTS managed_database_operations_backup_id_fkey;
ALTER TABLE managed_database_operations ADD CONSTRAINT managed_database_operations_backup_id_fkey
    FOREIGN KEY (backup_id) REFERENCES managed_database_operations(id) ON DELETE CASCADE;
ALTER TABLE managed_database_operations DROP COLUMN IF EXISTS scheduled;
DROP INDEX IF EXISTS managed_databases_backup_next_idx;
ALTER TABLE managed_databases DROP COLUMN IF EXISTS backup_next_at, DROP COLUMN IF EXISTS backup_keep;
