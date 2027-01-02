-- The same work many times (#494): one sandbox for each item, and what came out of it.
CREATE TABLE sandbox_batches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    template TEXT NOT NULL,
    command TEXT[] NOT NULL,
    max_concurrency INT NOT NULL CHECK (max_concurrency BETWEEN 1 AND 50),
    attempts INT NOT NULL CHECK (attempts BETWEEN 1 AND 5),
    timeout_seconds INT NOT NULL CHECK (timeout_seconds BETWEEN 1 AND 86400),
    artifacts TEXT[] NOT NULL,
    -- How to create the sandbox of each item. It can have secrets, so all of it is encrypted.
    sandbox_ciphertext BYTEA NOT NULL,
    sandbox_nonce BYTEA NOT NULL,
    -- Its sandboxes are of this person, with what they can do at that time.
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    cancelled_at TIMESTAMPTZ,
    -- Nothing waits and nothing runs.
    finished_at TIMESTAMPTZ
);
CREATE INDEX sandbox_batches_open_idx ON sandbox_batches (created_at) WHERE finished_at IS NULL;
CREATE INDEX sandbox_batches_project_idx ON sandbox_batches (project_id, created_at DESC);
ALTER TABLE sandbox_batches ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_batches FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_batches_tenant_policy ON sandbox_batches
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_batches TO norix_app;

CREATE TABLE sandbox_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    batch_id UUID NOT NULL REFERENCES sandbox_batches(id) ON DELETE CASCADE,
    position INT NOT NULL,
    name TEXT NOT NULL,
    -- Empty: the one of the batch.
    command TEXT[] NOT NULL,
    env JSONB NOT NULL,
    input BYTEA NOT NULL,
    state TEXT NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'running', 'succeeded', 'failed', 'timeout', 'cancelled')),
    attempt INT NOT NULL DEFAULT 0,
    next_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- The panel that runs it says every few seconds that it is still there.
    lease_until TIMESTAMPTZ,
    sandbox_id TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '',
    exit_code INT NOT NULL DEFAULT 0,
    stdout TEXT NOT NULL DEFAULT '',
    stderr TEXT NOT NULL DEFAULT '',
    output_cut BOOLEAN NOT NULL DEFAULT FALSE,
    stored_key TEXT NOT NULL DEFAULT '',
    stored_in UUID,
    stored_bytes BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    UNIQUE (batch_id, position)
);
CREATE INDEX sandbox_runs_open_idx ON sandbox_runs (batch_id, state, position) WHERE state IN ('waiting', 'running');
ALTER TABLE sandbox_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_runs_tenant_policy ON sandbox_runs
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_runs TO norix_app;
