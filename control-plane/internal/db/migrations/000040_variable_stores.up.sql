-- #249: scoped variable stores (org / team / project / environment / application).
-- environment scope_id is a plain UUID until project_environments lands (#223).

CREATE TYPE variable_scope_type AS ENUM (
    'organization',
    'team',
    'project',
    'environment',
    'application'
);

CREATE TABLE variable_stores (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    scope_type variable_scope_type NOT NULL,
    scope_id UUID NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, scope_type, scope_id),
    UNIQUE (organization_id, id)
);

CREATE INDEX variable_stores_org_scope_idx
    ON variable_stores (organization_id, scope_type, scope_id);

CREATE TABLE variable_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    store_id UUID NOT NULL,
    key TEXT NOT NULL,
    ciphertext BYTEA NOT NULL,
    nonce BYTEA NOT NULL,
    is_secret BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (organization_id, store_id)
        REFERENCES variable_stores(organization_id, id) ON DELETE CASCADE,
    UNIQUE (store_id, key),
    CHECK (char_length(trim(key)) > 0)
);

CREATE INDEX variable_entries_store_idx ON variable_entries (store_id);

CREATE TABLE workload_variable_refs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    workload_id UUID NOT NULL,
    store_id UUID NOT NULL,
    entry_key TEXT NOT NULL,
    alias TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (organization_id, workload_id)
        REFERENCES workloads(organization_id, id) ON DELETE CASCADE,
    FOREIGN KEY (organization_id, store_id)
        REFERENCES variable_stores(organization_id, id) ON DELETE CASCADE,
    UNIQUE (workload_id, store_id, entry_key),
    CHECK (char_length(trim(entry_key)) > 0)
);

CREATE INDEX workload_variable_refs_workload_idx
    ON workload_variable_refs (workload_id);

ALTER TABLE variable_stores ENABLE ROW LEVEL SECURITY;
ALTER TABLE variable_stores FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS variable_stores_tenant_policy ON variable_stores;
CREATE POLICY variable_stores_tenant_policy ON variable_stores USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);

ALTER TABLE variable_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE variable_entries FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS variable_entries_tenant_policy ON variable_entries;
CREATE POLICY variable_entries_tenant_policy ON variable_entries USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);

ALTER TABLE workload_variable_refs ENABLE ROW LEVEL SECURITY;
ALTER TABLE workload_variable_refs FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS workload_variable_refs_tenant_policy ON workload_variable_refs;
CREATE POLICY workload_variable_refs_tenant_policy ON workload_variable_refs USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);

GRANT SELECT, INSERT, UPDATE, DELETE ON
    variable_stores, variable_entries, workload_variable_refs TO norix_app;