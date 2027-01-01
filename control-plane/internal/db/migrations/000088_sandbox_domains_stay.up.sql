-- The name of a sandbox that ended stays with its organization for a while (#476): its DNS still points here.
ALTER TABLE sandbox_domains ADD COLUMN freed_at TIMESTAMPTZ;
ALTER TABLE sandbox_domains ALTER COLUMN sandbox_id DROP NOT NULL;
ALTER TABLE sandbox_domains DROP CONSTRAINT sandbox_domains_sandbox_id_fkey;
ALTER TABLE sandbox_domains ADD CONSTRAINT sandbox_domains_sandbox_id_fkey FOREIGN KEY (sandbox_id) REFERENCES sandboxes(id) ON DELETE SET NULL;
CREATE OR REPLACE FUNCTION sandbox_domains_free() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE sandbox_domains SET freed_at = NOW() WHERE sandbox_id = NEW.id;
    RETURN NULL;
END $$;
-- Also of the apps of other organizations, which a person cannot see: it only answers yes or no.
CREATE FUNCTION domain_of_an_app(name TEXT) RETURNS BOOLEAN LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public AS
    $$ SELECT EXISTS (SELECT 1 FROM public.domain_routes WHERE hostname = name) $$;
