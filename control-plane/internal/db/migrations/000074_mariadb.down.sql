-- It fails while there is a MariaDB: the version before does not know it.
ALTER TABLE managed_databases DROP CONSTRAINT managed_databases_engine_check;
ALTER TABLE managed_databases ADD CONSTRAINT managed_databases_engine_check CHECK (engine IN ('postgres', 'mysql', 'redis', 'mongodb'));
