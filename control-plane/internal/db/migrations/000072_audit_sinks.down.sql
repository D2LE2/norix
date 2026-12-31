UPDATE notification_channels SET events = events - 'export.late';
DROP TABLE audit_sinks;
DROP INDEX audit_events_position_idx;
ALTER TABLE audit_events DROP COLUMN position;
DROP SEQUENCE audit_position_seq;
