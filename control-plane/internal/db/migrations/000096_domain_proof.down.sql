CREATE OR REPLACE FUNCTION domain_of_an_app(name TEXT) RETURNS BOOLEAN LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public AS
    $$ SELECT EXISTS (SELECT 1 FROM public.domain_routes WHERE public.same_visitors(hostname, name)) $$;
DROP FUNCTION IF EXISTS is_below(TEXT, TEXT);
ALTER TABLE sandbox_domains DROP COLUMN waits_proof;
ALTER TABLE domain_routes DROP COLUMN waits_proof;
DROP TABLE domain_proofs;
ALTER TABLE organizations DROP COLUMN domain_proof;
