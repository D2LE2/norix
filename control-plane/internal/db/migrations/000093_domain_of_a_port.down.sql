DROP FUNCTION IF EXISTS domain_of_another_port(TEXT, UUID);
CREATE OR REPLACE FUNCTION domain_of_an_app(name TEXT) RETURNS BOOLEAN LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public AS
    $$ SELECT EXISTS (SELECT 1 FROM public.domain_routes WHERE hostname = name) $$;
DROP FUNCTION IF EXISTS same_visitors(TEXT, TEXT);
