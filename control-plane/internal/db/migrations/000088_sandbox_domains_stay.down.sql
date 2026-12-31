DELETE FROM sandbox_domains WHERE freed_at IS NOT NULL OR sandbox_id IS NULL;
DROP FUNCTION IF EXISTS domain_of_an_app(TEXT);
CREATE OR REPLACE FUNCTION sandbox_domains_free() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM sandbox_domains WHERE sandbox_id = NEW.id;
    RETURN NULL;
END $$;
ALTER TABLE sandbox_domains DROP CONSTRAINT sandbox_domains_sandbox_id_fkey;
ALTER TABLE sandbox_domains ADD CONSTRAINT sandbox_domains_sandbox_id_fkey FOREIGN KEY (sandbox_id) REFERENCES sandboxes(id) ON DELETE CASCADE;
ALTER TABLE sandbox_domains ALTER COLUMN sandbox_id SET NOT NULL;
ALTER TABLE sandbox_domains DROP COLUMN freed_at;
