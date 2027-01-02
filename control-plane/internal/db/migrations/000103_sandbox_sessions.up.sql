-- Sandboxes that work together (#488): a private network of their own, in one node, and one end for all of them.
CREATE TABLE sandbox_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    max_sandboxes INT NOT NULL CHECK (max_sandboxes BETWEEN 1 AND 20),
    -- Of all of them together. 0: only the quota of the team.
    max_cpu INT NOT NULL DEFAULT 0 CHECK (max_cpu >= 0),
    max_memory_mb INT NOT NULL DEFAULT 0 CHECK (max_memory_mb >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX sandbox_sessions_name_idx ON sandbox_sessions (project_id, name) WHERE ended_at IS NULL;
ALTER TABLE sandbox_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_sessions_tenant_policy ON sandbox_sessions
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_sessions TO norix_app;

ALTER TABLE sandboxes
    ADD COLUMN session_id UUID REFERENCES sandbox_sessions(id) ON DELETE SET NULL,
    -- The others find it as <session_name>.session.
    ADD COLUMN session_name TEXT NOT NULL DEFAULT '';
CREATE INDEX sandboxes_session_idx ON sandboxes (session_id) WHERE session_id IS NOT NULL;
ALTER TABLE nodes ADD COLUMN sandbox_sessions BOOLEAN NOT NULL DEFAULT FALSE;
