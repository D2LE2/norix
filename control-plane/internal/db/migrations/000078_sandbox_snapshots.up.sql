-- Copies of sandboxes, and sandboxes that are paused with their programs (#403, #423, #429, #430).
CREATE TABLE sandbox_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    -- Where it came from. That sandbox may not exist any more.
    sandbox_id UUID,
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    -- With the programs where they were, and not only the files.
    memory BOOLEAN NOT NULL DEFAULT FALSE,
    -- For a fork: it goes away when its sandboxes started, and nobody sees it.
    internal BOOLEAN NOT NULL DEFAULT FALSE,
    state TEXT NOT NULL DEFAULT 'creating' CHECK (state IN ('creating', 'ready', 'failed')),
    message TEXT NOT NULL DEFAULT '',
    size_bytes BIGINT NOT NULL DEFAULT 0,
    -- What a sandbox needs to start from it.
    tier TEXT NOT NULL,
    template TEXT NOT NULL,
    cpu INTEGER NOT NULL,
    memory_mb INTEGER NOT NULL,
    disk_mb INTEGER NOT NULL,
    env_vars JSONB NOT NULL DEFAULT '{}'::jsonb,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX sandbox_snapshots_name_idx ON sandbox_snapshots (project_id, name) WHERE NOT internal AND state <> 'failed';
CREATE INDEX sandbox_snapshots_node_idx ON sandbox_snapshots (node_id);
ALTER TABLE sandbox_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_snapshots FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_snapshots_tenant_policy ON sandbox_snapshots
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_snapshots TO norix_app;

ALTER TABLE sandboxes DROP CONSTRAINT sandboxes_state_check;
ALTER TABLE sandboxes
    ADD CONSTRAINT sandboxes_state_check
        CHECK (state IN ('creating', 'running', 'pausing', 'paused', 'stopping', 'stopped', 'failed', 'expired', 'deleted')),
    -- The copy that it starts from the first time.
    ADD COLUMN snapshot_id UUID,
    -- What happens when nobody uses it: stop, or pause with its programs.
    ADD COLUMN idle_action TEXT NOT NULL DEFAULT 'stop' CHECK (idle_action IN ('stop', 'pause'));
