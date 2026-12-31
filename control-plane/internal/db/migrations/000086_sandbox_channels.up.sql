-- With several panels (NORIX_PANEL_ADDRESS), the one that each node is connected to (#446). Only the server reads it.
CREATE TABLE sandbox_channels (
    node_id UUID PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    panel TEXT NOT NULL,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE sandbox_channels ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_channels FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_channels_tenant_policy ON sandbox_channels
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
