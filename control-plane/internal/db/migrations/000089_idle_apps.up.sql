-- Apps that stop when nobody visits them (#357, ADR-008). No app that exists changes.
ALTER TABLE workloads
    ADD COLUMN idle_seconds INT NOT NULL DEFAULT 0 CHECK (idle_seconds = 0 OR idle_seconds BETWEEN 60 AND 86400),
    ADD COLUMN wake_order BIGINT NOT NULL DEFAULT 0,
    -- What its node said the last time: ObservedIdle of agent.proto.
    ADD COLUMN idle JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE nodes ADD COLUMN idle_apps BOOLEAN NOT NULL DEFAULT FALSE;

-- The destinations that hear about every failure hear about this one too.
UPDATE notification_channels SET events = events || '["wake.failed"]'::jsonb
WHERE events ?& ARRAY['deploy.failed', 'node.down', 'backup.failed', 'job.failed', 'node.disk_low', 'export.late', 'replica.late'] AND NOT events ? 'wake.failed';
