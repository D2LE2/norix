-- Accounts of GitHub, GitLab and Gitea, and the apps that come from them (#327, docs/adr/ADR-012).
CREATE TABLE git_connections (
    id UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    provider TEXT NOT NULL CHECK (provider IN ('github', 'gitlab', 'gitea')),
    address TEXT NOT NULL,
    account TEXT NOT NULL,
    -- Of the GitHub App that this panel made. Without an installation, the person has not chosen repositories yet.
    app_id BIGINT NOT NULL DEFAULT 0,
    app_slug TEXT NOT NULL DEFAULT '',
    installation_id BIGINT NOT NULL DEFAULT 0,
    -- The private key of the App, or the access key of GitLab and Gitea.
    secret_ciphertext BYTEA NOT NULL,
    secret_nonce BYTEA NOT NULL,
    webhook_ciphertext BYTEA NOT NULL,
    webhook_nonce BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, provider, address, account)
);

-- Someone who went to GitHub and has not come back. It works once, for that person.
CREATE TABLE git_connection_states (
    state_hash TEXT PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    connection_id UUID NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE git_repositories (
    connection_id UUID NOT NULL REFERENCES git_connections(id) ON DELETE CASCADE,
    repository_id BIGINT NOT NULL,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    clone_url TEXT NOT NULL,
    -- GitLab and Gitea: a key that only reads this repository, so that the nodes never get the one of the account.
    key_id BIGINT NOT NULL DEFAULT 0,
    key_ciphertext BYTEA,
    key_nonce BYTEA,
    -- The identity of its SSH server, as a line of known_hosts.
    known_host TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (connection_id, repository_id)
);

CREATE TABLE git_links (
    workload_id UUID PRIMARY KEY REFERENCES workloads(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    connection_id UUID NOT NULL,
    repository_id BIGINT NOT NULL,
    on_push BOOLEAN NOT NULL DEFAULT FALSE,
    on_pull_request BOOLEAN NOT NULL DEFAULT FALSE,
    FOREIGN KEY (connection_id, repository_id) REFERENCES git_repositories (connection_id, repository_id) ON DELETE CASCADE
);
CREATE INDEX git_links_repository ON git_links (connection_id, repository_id);
-- A pull request has one preview.
CREATE UNIQUE INDEX git_links_previews ON git_links (connection_id, repository_id) WHERE on_pull_request;

ALTER TABLE pr_previews ADD COLUMN pull_url TEXT NOT NULL DEFAULT '';

DO $$
DECLARE
    name TEXT;
BEGIN
    FOREACH name IN ARRAY ARRAY['git_connections', 'git_connection_states', 'git_repositories', 'git_links'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', name);
        EXECUTE format('CREATE POLICY %I ON %I USING (organization_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)
            WITH CHECK (organization_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)', name || '_tenant_policy', name);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO norix_app', name);
    END LOOP;
END $$;
