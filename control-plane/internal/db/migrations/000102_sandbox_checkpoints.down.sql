ALTER TABLE nodes DROP COLUMN sandbox_restores;
ALTER TABLE sandboxes DROP COLUMN restore_generation, DROP COLUMN checkpoint_id;
DELETE FROM sandbox_snapshots WHERE checkpoint;
ALTER TABLE sandbox_snapshots
    DROP CONSTRAINT sandbox_snapshots_checkpoint_check,
    DROP COLUMN parent_id, DROP COLUMN metadata, DROP COLUMN label, DROP COLUMN checkpoint;
