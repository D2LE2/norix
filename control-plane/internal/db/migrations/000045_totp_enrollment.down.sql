-- Without the column these would become full sessions.
DELETE FROM sessions WHERE totp_enrollment;
ALTER TABLE sessions DROP COLUMN IF EXISTS totp_enrollment;
ALTER TABLE user_totp_secrets
    DROP COLUMN IF EXISTS pending_secret_enc,
    DROP COLUMN IF EXISTS pending_secret_nonce;
