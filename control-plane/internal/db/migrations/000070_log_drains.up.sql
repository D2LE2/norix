-- Where the logs, the metrics and the traces of the apps go, outside of Norix (#481).
CREATE TABLE log_drains (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    -- NULL: all the projects, and all the apps of the project.
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    workload_id UUID REFERENCES workloads(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('http', 'syslog', 'otlp')),
    -- What a person can see: no path, no keys.
    target_hint TEXT NOT NULL,
    -- The address, the headers and the key of the signature, encrypted.
    config_ciphertext BYTEA NOT NULL,
    config_nonce BYTEA NOT NULL,
    logs BOOLEAN NOT NULL,
    metrics BOOLEAN NOT NULL,
    traces BOOLEAN NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (logs OR metrics OR traces),
    CHECK (kind = 'otlp' OR NOT (metrics OR traces)),
    -- The apps receive the key of the destination of their traces: only the ones of its project.
    CHECK (NOT traces OR project_id IS NOT NULL)
);
CREATE INDEX log_drains_organization_idx ON log_drains (organization_id) WHERE enabled;

-- What each node sent.
CREATE TABLE log_drain_nodes (
    drain_id UUID NOT NULL REFERENCES log_drains(id) ON DELETE CASCADE,
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    sent BIGINT NOT NULL DEFAULT 0,
    dropped BIGINT NOT NULL DEFAULT 0,
    failed BIGINT NOT NULL DEFAULT 0,
    waiting_bytes BIGINT NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_sent_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (drain_id, node_id)
);

DO $$
DECLARE name TEXT;
BEGIN
    FOREACH name IN ARRAY ARRAY['log_drains', 'log_drain_nodes'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', name);
        EXECUTE format($policy$CREATE POLICY %I ON %I
            USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
            WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)$policy$, name || '_tenant_policy', name);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO norix_app', name);
    END LOOP;
END $$;
