-- The SSH key that reads the private repository of one app, or of one app with Compose (#328).
-- The private part is encrypted with AES-GCM and never leaves in an answer of the API.
CREATE TABLE IF NOT EXISTS deploy_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    workload_id UUID UNIQUE REFERENCES workloads(id) ON DELETE CASCADE,
    stack_id UUID UNIQUE REFERENCES compose_stacks(id) ON DELETE CASCADE,
    public_key TEXT NOT NULL,
    private_key_enc BYTEA NOT NULL,
    private_key_nonce BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK ((workload_id IS NULL) <> (stack_id IS NULL))
);
ALTER TABLE deploy_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE deploy_keys FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS deploy_keys_tenant_policy ON deploy_keys;
CREATE POLICY deploy_keys_tenant_policy ON deploy_keys USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
