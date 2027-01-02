-- What happens in a sandbox as OpenTelemetry traces (#489). Off in the drains that there are.
ALTER TABLE log_drains
    ADD COLUMN sandbox_traces BOOLEAN NOT NULL DEFAULT FALSE,
    DROP CONSTRAINT log_drains_check,
    ADD CONSTRAINT log_drains_check CHECK (logs OR metrics OR traces OR sandboxes OR sandbox_traces),
    ADD CONSTRAINT log_drains_sandbox_traces_check CHECK (NOT sandbox_traces OR (kind = 'otlp' AND workload_id IS NULL));
