-- The last code used: each one is accepted once (#366).
ALTER TABLE user_totp_secrets ADD COLUMN IF NOT EXISTS last_step BIGINT NOT NULL DEFAULT 0;
