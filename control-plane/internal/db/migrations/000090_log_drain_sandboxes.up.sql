-- What the commands of the sandboxes write can go outside too (#481). No destination that exists changes.
ALTER TABLE log_drains
    ADD COLUMN sandboxes BOOLEAN NOT NULL DEFAULT FALSE,
    DROP CONSTRAINT log_drains_check,
    ADD CONSTRAINT log_drains_check CHECK (logs OR metrics OR traces OR sandboxes),
    ADD CONSTRAINT log_drains_sandboxes_check CHECK (NOT sandboxes OR workload_id IS NULL);
