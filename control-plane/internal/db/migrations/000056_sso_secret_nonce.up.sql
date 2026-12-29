-- The client secret of an SSO provider was plain text (#641). The control plane encrypts the old rows
-- when it starts: a row without a nonce is still plain text.
ALTER TABLE sso_providers ADD COLUMN IF NOT EXISTS client_secret_nonce BYTEA;
