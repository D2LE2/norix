-- What the commands and the terminals of a sandbox wrote, to see it again (#489). Only of the sandboxes that say so.
ALTER TABLE sandboxes ADD COLUMN record BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE sandbox_policies ADD COLUMN record BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE nodes ADD COLUMN sandbox_recordings BOOLEAN NOT NULL DEFAULT FALSE;

-- They stay when the sandbox is gone, so there is no reference to it.
CREATE TABLE sandbox_recordings (
    id UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    sandbox_id UUID NOT NULL,
    sandbox_name TEXT NOT NULL,
    node_id UUID NOT NULL,
    terminal BOOLEAN NOT NULL,
    command TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    -- The node says each minute that it goes on.
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ended_at TIMESTAMPTZ,
    exit_code INT NOT NULL DEFAULT 0,
    parts INT NOT NULL DEFAULT 0,
    bytes BIGINT NOT NULL DEFAULT 0,
    -- Why the end is missing. Empty: all of it is here.
    cut TEXT NOT NULL DEFAULT '' CHECK (cut IN ('', 'size', 'space', 'panel', 'secrets'))
);
CREATE INDEX sandbox_recordings_organization_idx ON sandbox_recordings (organization_id, started_at DESC, id);
CREATE INDEX sandbox_recordings_sandbox_idx ON sandbox_recordings (sandbox_id, started_at DESC);

CREATE TABLE sandbox_recording_parts (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    recording_id UUID NOT NULL REFERENCES sandbox_recordings(id) ON DELETE CASCADE,
    part INT NOT NULL,
    data BYTEA NOT NULL,
    PRIMARY KEY (recording_id, part)
);

DO $$
DECLARE name TEXT;
BEGIN
    FOREACH name IN ARRAY ARRAY['sandbox_recordings', 'sandbox_recording_parts'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', name);
        EXECUTE format('CREATE POLICY %I ON %I USING (organization_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)
            WITH CHECK (organization_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)', name || '_tenant_policy', name);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO norix_app', name);
    END LOOP;
END $$;
