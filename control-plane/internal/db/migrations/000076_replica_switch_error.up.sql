-- Why the last change of primary did not end. last_error only says how the replica is now (#738).
ALTER TABLE managed_database_replicas ADD COLUMN switch_error TEXT NOT NULL DEFAULT '';
