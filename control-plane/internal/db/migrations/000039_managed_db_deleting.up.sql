-- #233: soft-delete lifecycle for managed databases (agent stop → purge row).
ALTER TABLE managed_databases DROP CONSTRAINT IF EXISTS managed_databases_status_check;
ALTER TABLE managed_databases
    ADD CONSTRAINT managed_databases_status_check
    CHECK (status IN ('provisioning', 'ready', 'failed', 'backing_up', 'restoring', 'deleting'));
