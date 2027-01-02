-- A new domain does not open until a code in its DNS proves whose it is, when the organization wants it (#829).
ALTER TABLE organizations ADD COLUMN domain_proof BOOLEAN NOT NULL DEFAULT FALSE;
CREATE TABLE domain_proofs (
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    domain TEXT NOT NULL,
    code TEXT NOT NULL,
    -- NULL: nobody has seen the code yet. Once it was there, it stays proved.
    proved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (organization_id, domain)
);
ALTER TABLE domain_proofs ENABLE ROW LEVEL SECURITY;
ALTER TABLE domain_proofs FORCE ROW LEVEL SECURITY;
CREATE POLICY domain_proofs_tenant_policy ON domain_proofs USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON domain_proofs TO norix_app;
ALTER TABLE domain_routes ADD COLUMN waits_proof BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE sandbox_domains ADD COLUMN waits_proof BOOLEAN NOT NULL DEFAULT FALSE;
-- The domain itself, its wildcard, or a name below it.
CREATE FUNCTION is_below(name TEXT, domain TEXT) RETURNS BOOLEAN LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, public AS
    $$ SELECT name = domain OR right(name, length(domain) + 1) = '.' || domain $$;
-- A Compose app has names too (#828).
CREATE OR REPLACE FUNCTION domain_of_an_app(name TEXT) RETURNS BOOLEAN LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public AS
    $$ SELECT EXISTS (SELECT 1 FROM public.domain_routes WHERE public.same_visitors(hostname, name))
           OR EXISTS (SELECT 1 FROM public.compose_stacks c, jsonb_each_text(c.domains) d WHERE public.same_visitors(d.value, name)) $$;
