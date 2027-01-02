-- The models that the sandboxes use without having their key (#486), what they used, and how much they can use.
CREATE TABLE sandbox_models (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    provider TEXT NOT NULL CHECK (provider IN ('anthropic', 'openai', 'compatible')),
    address TEXT NOT NULL,
    key_ciphertext BYTEA NOT NULL,
    key_nonce BYTEA NOT NULL,
    state TEXT NOT NULL DEFAULT 'checking' CHECK (state IN ('checking', 'works', 'key_refused')),
    message TEXT NOT NULL DEFAULT '',
    -- 0: no limit. The other two count the ones of this minute.
    requests_per_minute INTEGER NOT NULL DEFAULT 0 CHECK (requests_per_minute >= 0),
    minute_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    minute_requests INTEGER NOT NULL DEFAULT 0,
    prices JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, name)
);

CREATE TABLE sandbox_model_budgets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    model_id UUID NOT NULL REFERENCES sandbox_models(id) ON DELETE CASCADE,
    scope TEXT NOT NULL CHECK (scope IN ('organization', 'project', 'sandbox')),
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    unit TEXT NOT NULL CHECK (unit IN ('tokens', 'usd')),
    period TEXT NOT NULL CHECK (period IN ('day', 'week', 'month')),
    most DOUBLE PRECISION NOT NULL CHECK (most > 0),
    CHECK ((scope = 'project') = (project_id IS NOT NULL)),
    UNIQUE NULLS NOT DISTINCT (model_id, scope, project_id, unit, period)
);

-- The requests that are being answered now, with what they can use at most: two at once do not pass a budget.
CREATE TABLE sandbox_model_calls (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    model_id UUID NOT NULL REFERENCES sandbox_models(id) ON DELETE CASCADE,
    node_id UUID NOT NULL,
    sandbox_id UUID NOT NULL,
    sandbox_name TEXT NOT NULL,
    project_id UUID NOT NULL,
    model TEXT NOT NULL,
    tokens BIGINT NOT NULL,
    usd DOUBLE PRECISION NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX sandbox_model_calls_model_idx ON sandbox_model_calls (model_id);

-- Without a reference to the sandbox: one that ended still counts.
CREATE TABLE sandbox_model_usage (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    model_id UUID NOT NULL REFERENCES sandbox_models(id) ON DELETE CASCADE,
    sandbox_id UUID NOT NULL,
    sandbox_name TEXT NOT NULL,
    project_id UUID NOT NULL,
    model TEXT NOT NULL,
    day DATE NOT NULL,
    requests BIGINT NOT NULL DEFAULT 0,
    input BIGINT NOT NULL DEFAULT 0,
    cached BIGINT NOT NULL DEFAULT 0,
    output BIGINT NOT NULL DEFAULT 0,
    usd DOUBLE PRECISION NOT NULL DEFAULT 0,
    -- The provider did not say what these used. Never a zero: the budgets count the estimate.
    unknown_requests BIGINT NOT NULL DEFAULT 0,
    unknown_tokens BIGINT NOT NULL DEFAULT 0,
    unknown_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (model_id, day, sandbox_id, model)
);
CREATE INDEX sandbox_model_usage_sandbox_idx ON sandbox_model_usage (sandbox_id, day);

-- Without a reference: a sandbox whose model was disconnected says so.
ALTER TABLE sandboxes ADD COLUMN model_id UUID;
ALTER TABLE nodes ADD COLUMN sandbox_models BOOLEAN NOT NULL DEFAULT FALSE;

DO $$
DECLARE name TEXT;
BEGIN
    FOREACH name IN ARRAY ARRAY['sandbox_models', 'sandbox_model_budgets', 'sandbox_model_calls', 'sandbox_model_usage'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', name);
        EXECUTE format($policy$CREATE POLICY %I ON %I
            USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
            WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)$policy$, name || '_tenant_policy', name);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO norix_app', name);
    END LOOP;
END $$;
