-- The repository that a sandbox started with (#492): where it came from, and never a key.
ALTER TABLE sandboxes ADD COLUMN git JSONB;
