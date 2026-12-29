-- A new secret waits here until it is verified, so the current one keeps working (#504).
ALTER TABLE user_totp_secrets
    ADD COLUMN IF NOT EXISTS pending_secret_enc TEXT,
    ADD COLUMN IF NOT EXISTS pending_secret_nonce BYTEA;

-- A session that may only enrol a second factor.
ALTER TABLE sessions
    ADD COLUMN IF NOT EXISTS totp_enrollment BOOLEAN NOT NULL DEFAULT FALSE;
