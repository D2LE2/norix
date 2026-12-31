-- Managers of secrets outside of Norix: a variable has where the secret is, and not its value (#483).
CREATE TABLE secret_stores (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    -- NULL: all the projects.
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('vault', 'aws')),
    target_hint TEXT NOT NULL,
    -- The address and the credentials, encrypted.
    config_ciphertext BYTEA NOT NULL,
    config_nonce BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, name)
);
ALTER TABLE secret_stores ENABLE ROW LEVEL SECURITY;
ALTER TABLE secret_stores FORCE ROW LEVEL SECURITY;
CREATE POLICY secret_stores_tenant_policy ON secret_stores USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON secret_stores TO norix_app;
