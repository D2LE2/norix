UPDATE notification_channels SET events = events - 'node.disk_low';
DROP TABLE image_cleanups;
ALTER TABLE nodes DROP COLUMN automatic_image_cleanup, DROP COLUMN disk_alert, DROP COLUMN disk_total_mb;
