-- An app or a sandbox proves who it is with a token that Norix signs, instead of a saved key (#491).
-- Empty: it has no token. Otherwise, for whom the token is.
ALTER TABLE workloads ADD COLUMN identity_audience TEXT NOT NULL DEFAULT '';
ALTER TABLE sandboxes ADD COLUMN identity_audience TEXT NOT NULL DEFAULT '';

-- Each organization signs with its own keys, so a token of one is not good for another.
CREATE TABLE identity_keys (
    id TEXT PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    private_ciphertext BYTEA NOT NULL,
    private_nonce BYTEA NOT NULL,
    public_key JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX identity_keys_organization_idx ON identity_keys (organization_id, created_at);
ALTER TABLE identity_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE identity_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY identity_keys_tenant_policy ON identity_keys USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON identity_keys TO norix_app;
