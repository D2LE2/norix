UPDATE notification_channels SET events = events - 'wake.failed';
ALTER TABLE nodes DROP COLUMN idle_apps;
ALTER TABLE workloads DROP COLUMN idle, DROP COLUMN wake_order, DROP COLUMN idle_seconds;
