-- What starts a sandbox alone (#495). Its work is a batch that gets an item with each delivery.
ALTER TABLE sandbox_batches ADD COLUMN for_trigger BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE sandbox_runs
    -- Empty: it is not of a trigger. The same delivery twice is one item.
    ADD COLUMN delivery_id TEXT NOT NULL DEFAULT '',
    -- The message with its result: empty when nobody asked for it.
    ADD COLUMN result_state TEXT NOT NULL DEFAULT '' CHECK (result_state IN ('', 'waiting', 'sent', 'failed')),
    ADD COLUMN result_attempts INT NOT NULL DEFAULT 0,
    ADD COLUMN result_next_at TIMESTAMPTZ,
    ADD COLUMN result_error TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX sandbox_runs_delivery_idx ON sandbox_runs (batch_id, delivery_id) WHERE delivery_id <> '';
CREATE INDEX sandbox_runs_result_idx ON sandbox_runs (result_next_at) WHERE result_state = 'waiting';

CREATE TABLE sandbox_triggers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    batch_id UUID NOT NULL UNIQUE REFERENCES sandbox_batches(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('webhook', 'cron', 'nats')),
    paused BOOLEAN NOT NULL DEFAULT FALSE,
    -- NAME = where it is in the JSON of the delivery.
    variables JSONB NOT NULL,
    -- webhook: only these events of GitHub. Empty: all of them.
    events TEXT[] NOT NULL,
    secret_ciphertext BYTEA,
    secret_nonce BYTEA,
    schedule TEXT NOT NULL DEFAULT '',
    time_zone TEXT NOT NULL DEFAULT '',
    next_at TIMESTAMPTZ,
    queue_address TEXT NOT NULL DEFAULT '',
    queue_stream TEXT NOT NULL DEFAULT '',
    queue_subject TEXT NOT NULL DEFAULT '',
    queue_ciphertext BYTEA,
    queue_nonce BYTEA,
    result_url TEXT NOT NULL DEFAULT '',
    result_ciphertext BYTEA,
    result_nonce BYTEA,
    last_at TIMESTAMPTZ,
    -- Why the last delivery did not become an item, or why the queue does not answer.
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, name)
);
CREATE INDEX sandbox_triggers_next_idx ON sandbox_triggers (next_at) WHERE next_at IS NOT NULL;
CREATE INDEX sandbox_triggers_queue_idx ON sandbox_triggers (id) WHERE kind = 'nats' AND NOT paused;
ALTER TABLE sandbox_triggers ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_triggers FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_triggers_tenant_policy ON sandbox_triggers
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_triggers TO norix_app;
