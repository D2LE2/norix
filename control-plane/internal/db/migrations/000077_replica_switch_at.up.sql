-- When the last change of the main database started: its task goes first, and its failure leaves after a day (#738).
ALTER TABLE managed_database_replicas ADD COLUMN switch_at TIMESTAMPTZ;
