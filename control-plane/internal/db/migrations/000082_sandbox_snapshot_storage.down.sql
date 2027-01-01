ALTER TABLE sandbox_templates DROP COLUMN outside, DROP COLUMN used_at;
DROP TRIGGER sandbox_stored_gone ON sandbox_snapshots;
DROP FUNCTION sandbox_stored_gone();
DROP TABLE sandbox_stored_gone;
DROP TABLE sandbox_snapshot_nodes;
DELETE FROM sandbox_snapshots WHERE node_id IS NULL;
ALTER TABLE sandbox_snapshots
    DROP COLUMN stored_key, DROP COLUMN stored_in, DROP COLUMN stored_bytes, DROP COLUMN stored_secret, DROP COLUMN stored_nonce,
    ALTER COLUMN node_id SET NOT NULL,
    DROP CONSTRAINT sandbox_snapshots_node_id_fkey,
    ADD CONSTRAINT sandbox_snapshots_node_id_fkey FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE;
