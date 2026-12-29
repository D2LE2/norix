-- A backup of the panel that comes back from outside must be the one that Norix wrote (#678).
ALTER TABLE backups ADD COLUMN IF NOT EXISTS sha256 TEXT NOT NULL DEFAULT '';
