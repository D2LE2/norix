UPDATE managed_databases SET status = 'failed' WHERE status = 'deleting';
ALTER TABLE managed_databases DROP CONSTRAINT IF EXISTS managed_databases_status_check;
ALTER TABLE managed_databases
    ADD CONSTRAINT managed_databases_status_check
    CHECK (status IN ('provisioning', 'ready', 'failed', 'backing_up', 'restoring'));
