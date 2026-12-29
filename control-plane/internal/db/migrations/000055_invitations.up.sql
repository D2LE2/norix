-- A person enters the organization with a link that works once (#305). Only the hash of its token is kept.
CREATE TABLE IF NOT EXISTS organization_invitations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    email_normalized TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    token_hash BYTEA NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    invited_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    UNIQUE (organization_id, email_normalized)
);
ALTER TABLE organization_invitations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_invitations FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS organization_invitations_tenant_policy ON organization_invitations;
CREATE POLICY organization_invitations_tenant_policy ON organization_invitations USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);

-- The first sign-in with SSO made every person an owner of the default team, also the members.
-- Nothing else writes that role for them. FORCE would hide the rows from the owner of the table.
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE team_members NO FORCE ROW LEVEL SECURITY;
UPDATE team_members m SET role = 'member' FROM users u
WHERE u.id = m.user_id AND u.organization_id = m.organization_id AND u.role = 'member' AND m.role = 'owner';
ALTER TABLE team_members FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
