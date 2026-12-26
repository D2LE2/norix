-- Automatic backups of managed databases, and deletion of the old ones (#522).
ALTER TABLE managed_databases
    ADD COLUMN IF NOT EXISTS backup_keep INTEGER NOT NULL DEFAULT 7 CHECK (backup_keep BETWEEN 1 AND 100),
    ADD COLUMN IF NOT EXISTS backup_next_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS managed_databases_backup_next_idx
    ON managed_databases (backup_next_at) WHERE backup_next_at IS NOT NULL;

ALTER TABLE managed_database_operations ADD COLUMN IF NOT EXISTS scheduled BOOLEAN NOT NULL DEFAULT FALSE;
-- 'deleting': its file still has to go from the node (node_id) or from S3 (remote).
ALTER TABLE managed_database_operations DROP CONSTRAINT IF EXISTS managed_database_operations_status_check;
ALTER TABLE managed_database_operations ADD CONSTRAINT managed_database_operations_status_check
    CHECK (status IN ('pending', 'running', 'done', 'failed', 'deleting'));
-- The history of a restore stays when its backup goes.
ALTER TABLE managed_database_operations DROP CONSTRAINT IF EXISTS managed_database_operations_backup_id_fkey;
ALTER TABLE managed_database_operations ADD CONSTRAINT managed_database_operations_backup_id_fkey
    FOREIGN KEY (backup_id) REFERENCES managed_database_operations(id) ON DELETE SET NULL;

-- Old versions stored a schedule that nothing ran. The owner of a table is not always a superuser,
-- and FORCE would hide every row from these updates.
ALTER TABLE managed_databases NO FORCE ROW LEVEL SECURITY;
UPDATE managed_databases SET backup_schedule = '' WHERE backup_schedule <> '';
ALTER TABLE managed_databases FORCE ROW LEVEL SECURITY;

-- Who already hears about failures also hears about a backup that fails.
ALTER TABLE notification_channels NO FORCE ROW LEVEL SECURITY;
UPDATE notification_channels SET events = events || '["backup.failed"]'::jsonb
WHERE (events ? 'deploy.failed' OR events ? 'node.down') AND NOT events ? 'backup.failed';
ALTER TABLE notification_channels FORCE ROW LEVEL SECURITY;
