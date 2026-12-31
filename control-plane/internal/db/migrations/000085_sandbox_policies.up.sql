-- What the sandboxes of an organization or of a project can be (#447), and the exceptions that an owner accepted.
CREATE TABLE sandbox_policies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    -- NULL: for all the projects. The one of a project is added to it.
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    -- The least: empty, require-gvisor or require-microvm.
    isolation TEXT NOT NULL DEFAULT '',
    -- Empty: any.
    templates JSONB NOT NULL DEFAULT '[]'::jsonb,
    -- The most: open, restricted or deny.
    egress_mode TEXT NOT NULL DEFAULT 'open',
    egress_allow JSONB NOT NULL DEFAULT '[]'::jsonb,
    -- What it does not permit can be asked to an owner.
    approvals BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE NULLS NOT DISTINCT (organization_id, project_id)
);
ALTER TABLE sandbox_policies ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_policies FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_policies_tenant_policy ON sandbox_policies
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_policies TO norix_app;

CREATE TABLE sandbox_approvals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    email TEXT NOT NULL,
    -- What was asked, for a person, and its mark: the answer is only for this.
    wants TEXT NOT NULL,
    mark TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'approved', 'refused')),
    answered_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    until TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '7 days',
    UNIQUE (organization_id, mark)
);
ALTER TABLE sandbox_approvals ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_approvals FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_approvals_tenant_policy ON sandbox_approvals
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_approvals TO norix_app;
