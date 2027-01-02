-- Points where a sandbox can go back to (#487): copies that are of one sandbox, in a tree, and that end with it.
ALTER TABLE sandbox_snapshots
    ADD COLUMN checkpoint BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN label TEXT NOT NULL DEFAULT '',
    ADD COLUMN metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN parent_id UUID REFERENCES sandbox_snapshots(id) ON DELETE SET NULL,
    ADD CONSTRAINT sandbox_snapshots_checkpoint_check CHECK (NOT checkpoint OR (sandbox_id IS NOT NULL AND NOT internal));
CREATE INDEX sandbox_snapshots_checkpoint_idx ON sandbox_snapshots (sandbox_id, created_at) WHERE checkpoint;
CREATE INDEX sandbox_snapshots_parent_idx ON sandbox_snapshots (parent_id) WHERE parent_id IS NOT NULL;

ALTER TABLE sandboxes
    -- Where it is in its tree: the last one that it made, or the one that it went back to.
    ADD COLUMN checkpoint_id UUID REFERENCES sandbox_snapshots(id) ON DELETE SET NULL,
    -- The generation in which it goes back to its copy. Another start does not do it again.
    ADD COLUMN restore_generation BIGINT NOT NULL DEFAULT 0;
ALTER TABLE nodes ADD COLUMN sandbox_restores BOOLEAN NOT NULL DEFAULT FALSE;
