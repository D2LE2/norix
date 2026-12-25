-- The secret of a push webhook is no longer the token of its address (#367). Tokens without a secret
-- are from earlier versions.
ALTER TABLE webhook_tokens
    ADD COLUMN IF NOT EXISTS secret_ciphertext BYTEA,
    ADD COLUMN IF NOT EXISTS secret_nonce BYTEA,
    ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ;
