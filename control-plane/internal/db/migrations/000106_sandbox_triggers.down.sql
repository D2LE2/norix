DELETE FROM sandbox_batches WHERE for_trigger;
DROP TABLE sandbox_triggers;
ALTER TABLE sandbox_runs DROP COLUMN delivery_id, DROP COLUMN result_state, DROP COLUMN result_attempts, DROP COLUMN result_next_at, DROP COLUMN result_error;
ALTER TABLE sandbox_batches DROP COLUMN for_trigger;
