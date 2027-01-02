-- What a sandbox can only do after a person says yes (#490): the rules, and each time that it waits for an answer.
ALTER TABLE sandbox_policies
    ADD COLUMN hold_addresses JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN hold_credentials JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN hold_commands JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE TABLE sandbox_holds (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    sandbox_id UUID NOT NULL REFERENCES sandboxes(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('address', 'credential', 'command')),
    -- The whole thing, for who answers. The mark is of everything that it has, so a yes is only for this.
    what TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    mark TEXT NOT NULL,
    asked_by TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'approved', 'denied', 'used')),
    answered_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Of the question, and then of the answer.
    until TIMESTAMPTZ NOT NULL
);
CREATE INDEX sandbox_holds_sandbox_idx ON sandbox_holds (sandbox_id, mark, created_at DESC);
CREATE INDEX sandbox_holds_created_idx ON sandbox_holds (organization_id, created_at DESC);
ALTER TABLE sandbox_holds ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_holds FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_holds_tenant_policy ON sandbox_holds
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_holds TO norix_app;
ALTER TABLE nodes ADD COLUMN sandbox_holds BOOLEAN NOT NULL DEFAULT FALSE;
-- The destinations that hear about everything hear about this too.
UPDATE notification_channels SET events = events || '["sandbox.waits"]'::jsonb
WHERE events ?& ARRAY['deploy.failed', 'deploy.succeeded', 'node.down', 'backup.failed', 'job.failed', 'node.disk_low', 'export.late', 'replica.late', 'wake.failed'] AND NOT events ? 'sandbox.waits';
