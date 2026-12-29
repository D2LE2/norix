ALTER TABLE webhook_tokens
    DROP COLUMN IF EXISTS last_used_at,
    DROP COLUMN IF EXISTS secret_nonce,
    DROP COLUMN IF EXISTS secret_ciphertext;
