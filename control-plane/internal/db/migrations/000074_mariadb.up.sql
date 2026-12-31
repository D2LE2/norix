-- MariaDB as a managed database (#739).
ALTER TABLE managed_databases DROP CONSTRAINT managed_databases_engine_check;
ALTER TABLE managed_databases ADD CONSTRAINT managed_databases_engine_check CHECK (engine IN ('postgres', 'mysql', 'mariadb', 'redis', 'mongodb'));
