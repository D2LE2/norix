-- What happened to each sandbox, what it reached and what it used (#406, #409, #412, #444). They stay after the
-- sandbox, for a while.
CREATE TABLE sandbox_events (
    id BIGSERIAL PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    sandbox_id UUID NOT NULL,
    -- A state, or: command, signal.
    kind TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX sandbox_events_sandbox_idx ON sandbox_events (sandbox_id, id DESC);
CREATE INDEX sandbox_events_old_idx ON sandbox_events (created_at);

-- One line for each destination: how many times, and how much was sent.
CREATE TABLE sandbox_reached (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    sandbox_id UUID NOT NULL,
    destination TEXT NOT NULL,
    port INTEGER NOT NULL, -- 0: a name that was not answered, or many destinations together.
    allowed BOOLEAN NOT NULL,
    attempts BIGINT NOT NULL DEFAULT 0,
    sent_bytes BIGINT NOT NULL DEFAULT 0,
    first_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (sandbox_id, destination, port, allowed)
);
CREATE INDEX sandbox_reached_old_idx ON sandbox_reached (last_at);

-- One line for each sandbox and day.
CREATE TABLE sandbox_usage (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL,
    sandbox_id UUID NOT NULL,
    sandbox_name TEXT NOT NULL,
    day DATE NOT NULL,
    running_seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    cpu_seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    -- Memory that it really used, by the time that it used it.
    memory_mb_seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    disk_mb_seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    sent_bytes BIGINT NOT NULL DEFAULT 0,
    received_bytes BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (sandbox_id, day)
);
CREATE INDEX sandbox_usage_day_idx ON sandbox_usage (organization_id, day);

-- The last sample of the node: its counters grow since the sandbox started.
CREATE TABLE sandbox_samples (
    sandbox_id UUID PRIMARY KEY REFERENCES sandboxes(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    sampled_at TIMESTAMPTZ NOT NULL,
    cpu_us BIGINT NOT NULL,
    memory_bytes BIGINT NOT NULL,
    disk_bytes BIGINT NOT NULL,
    sent_bytes BIGINT NOT NULL,
    received_bytes BIGINT NOT NULL,
    -- Part of the processors that it had, in the last sample.
    cpu_percent DOUBLE PRECISION NOT NULL DEFAULT 0
);

CREATE TABLE sandbox_limits (
    organization_id UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    -- watch: only say it. limit: the node also refuses what is over. stop: the sandbox also stops.
    mode TEXT NOT NULL DEFAULT 'watch' CHECK (mode IN ('watch', 'limit', 'stop')),
    connections INTEGER NOT NULL DEFAULT 1000 CHECK (connections BETWEEN 0 AND 1000000),
    mbit INTEGER NOT NULL DEFAULT 0 CHECK (mbit BETWEEN 0 AND 1000000),
    destinations INTEGER NOT NULL DEFAULT 300 CHECK (destinations BETWEEN 0 AND 1000000),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

DO $$
DECLARE name TEXT;
BEGIN
    FOREACH name IN ARRAY ARRAY['sandbox_events', 'sandbox_reached', 'sandbox_usage', 'sandbox_samples', 'sandbox_limits'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', name);
        EXECUTE format($policy$CREATE POLICY %I ON %I
            USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
            WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)$policy$, name || '_tenant_policy', name);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO norix_app', name);
    END LOOP;
END $$;
GRANT USAGE ON SEQUENCE sandbox_events_id_seq TO norix_app;

-- Whatever changes the state, it is written.
CREATE FUNCTION sandbox_state_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' OR NEW.state <> OLD.state THEN
        INSERT INTO sandbox_events (organization_id, sandbox_id, kind, detail) VALUES (NEW.organization_id, NEW.id, NEW.state, NEW.state_message);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER sandbox_state_event AFTER INSERT OR UPDATE OF state ON sandboxes FOR EACH ROW EXECUTE FUNCTION sandbox_state_event();
