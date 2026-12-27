-- SQL cannot decrypt: without the nonce the secret is useless, so it must be written again.
ALTER TABLE sso_providers NO FORCE ROW LEVEL SECURITY;
UPDATE sso_providers SET client_secret_enc = '' WHERE client_secret_nonce IS NOT NULL;
ALTER TABLE sso_providers FORCE ROW LEVEL SECURITY;
ALTER TABLE sso_providers DROP COLUMN IF EXISTS client_secret_nonce;
