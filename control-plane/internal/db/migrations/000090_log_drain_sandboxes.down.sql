DELETE FROM log_drains WHERE NOT (logs OR metrics OR traces);
ALTER TABLE log_drains
    DROP CONSTRAINT log_drains_sandboxes_check,
    DROP CONSTRAINT log_drains_check,
    DROP COLUMN sandboxes,
    ADD CONSTRAINT log_drains_check CHECK (logs OR metrics OR traces);
