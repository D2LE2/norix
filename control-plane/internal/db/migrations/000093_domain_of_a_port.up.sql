-- Two names where one hides the other in the proxy: the same one, or the wildcard above it (#828).
CREATE FUNCTION same_visitors(a TEXT, b TEXT) RETURNS BOOLEAN LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, public AS
    $$ SELECT a = b OR a = '*' || substr(b, strpos(b, '.')) OR b = '*' || substr(a, strpos(a, '.')) $$;
CREATE OR REPLACE FUNCTION domain_of_an_app(name TEXT) RETURNS BOOLEAN LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public AS
    $$ SELECT EXISTS (SELECT 1 FROM public.domain_routes WHERE public.same_visitors(hostname, name)) $$;
-- The ports of other organizations, which a person cannot see: it only answers yes or no. Also the names that
-- wait for their organization after their sandbox ended.
CREATE FUNCTION domain_of_another_port(name TEXT, organization UUID) RETURNS BOOLEAN LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public AS
    $$ SELECT EXISTS (SELECT 1 FROM public.sandbox_domains WHERE organization_id <> organization AND public.same_visitors(hostname, name)) $$;
