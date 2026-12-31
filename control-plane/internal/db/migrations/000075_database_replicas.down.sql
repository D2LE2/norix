UPDATE notification_channels SET events = events - 'replica.late';
DROP TABLE managed_database_replicas;
ALTER TABLE managed_databases DROP COLUMN role_generation;
ALTER TABLE managed_databases DROP COLUMN volume_name;
