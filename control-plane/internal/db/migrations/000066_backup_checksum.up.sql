-- A backup of the panel that comes back from the bucket must be the one that went there (#678).
ALTER TABLE backups ADD COLUMN sha256 TEXT NOT NULL DEFAULT '';
