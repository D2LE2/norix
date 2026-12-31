-- The audit log, sent to other systems as it is written (#485).

-- The place of each event in what is sent. One process gives it, to events that are already saved: a
-- transaction that ends late takes a later place, and is not jumped over. NULL: nobody wants it outside.
ALTER TABLE audit_events ADD COLUMN position BIGINT;
CREATE SEQUENCE audit_position_seq;
CREATE INDEX audit_events_position_idx ON audit_events (organization_id, position) WHERE position IS NOT NULL;

CREATE TABLE audit_sinks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('webhook', 'syslog', 's3')),
    -- What a person can see: no path, no keys.
    target_hint TEXT NOT NULL,
    -- The address and the keys, encrypted.
    config_ciphertext BYTEA NOT NULL,
    config_nonce BYTEA NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    -- Events with a smaller id are from before the sink.
    first_event BIGINT NOT NULL,
    -- The last place that arrived.
    cursor BIGINT NOT NULL,
    sent BIGINT NOT NULL DEFAULT 0,
    failures INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    last_sent_at TIMESTAMPTZ,
    next_try_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- When it told people that it is late. NULL: it is not.
    alerted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE audit_sinks ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_sinks FORCE ROW LEVEL SECURITY;
CREATE POLICY audit_sinks_tenant_policy ON audit_sinks USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON audit_sinks TO norix_app;

-- The destinations that hear about every failure hear about this one too.
UPDATE notification_channels SET events = events || '["export.late"]'::jsonb
WHERE events ?& ARRAY['deploy.failed', 'node.down', 'backup.failed', 'job.failed', 'node.disk_low'] AND NOT events ? 'export.late';
