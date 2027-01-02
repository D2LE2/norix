DELETE FROM log_drains WHERE NOT (logs OR metrics OR traces OR sandboxes);
ALTER TABLE log_drains
    DROP CONSTRAINT log_drains_check,
    DROP COLUMN sandbox_traces,
    ADD CONSTRAINT log_drains_check CHECK (logs OR metrics OR traces OR sandboxes);
