-- A name of a person for a port of a sandbox (#437). One name is of one sandbox in all the server.
CREATE TABLE sandbox_domains (
    hostname TEXT PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    sandbox_id UUID NOT NULL REFERENCES sandboxes(id) ON DELETE CASCADE,
    port INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX sandbox_domains_sandbox_idx ON sandbox_domains (sandbox_id);
ALTER TABLE sandbox_domains ENABLE ROW LEVEL SECURITY;
ALTER TABLE sandbox_domains FORCE ROW LEVEL SECURITY;
CREATE POLICY sandbox_domains_tenant_policy ON sandbox_domains
    USING (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON sandbox_domains TO norix_app;
-- A sandbox that ends leaves its names free.
CREATE FUNCTION sandbox_domains_free() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM sandbox_domains WHERE sandbox_id = NEW.id;
    RETURN NULL;
END $$;
CREATE TRIGGER sandbox_domains_free AFTER UPDATE OF state ON sandboxes FOR EACH ROW
    WHEN (NEW.state IN ('deleted', 'expired') AND OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION sandbox_domains_free();
