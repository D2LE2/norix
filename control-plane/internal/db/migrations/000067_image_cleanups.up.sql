-- The disk where Docker keeps its data, on each node (#732). A total of 0: the agent is older and does not say it.
ALTER TABLE nodes
    ADD COLUMN disk_total_mb BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN disk_alert TEXT NOT NULL DEFAULT '' CHECK (disk_alert IN ('', 'low', 'critical')),
    -- Nothing is removed on its own until somebody turns it on.
    ADD COLUMN automatic_image_cleanup BOOLEAN NOT NULL DEFAULT FALSE;

-- What the nodes removed, or would remove.
CREATE TABLE image_cleanups (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    node_id UUID NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done', 'failed')),
    list_only BOOLEAN NOT NULL DEFAULT FALSE,
    automatic BOOLEAN NOT NULL DEFAULT FALSE,
    -- Of a pending one: what the person saw. Then: what happened with each image.
    images JSONB NOT NULL DEFAULT '[]'::jsonb,
    freed_bytes BIGINT NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX image_cleanups_node_idx ON image_cleanups (node_id, created_at DESC);
ALTER TABLE image_cleanups ENABLE ROW LEVEL SECURITY;
ALTER TABLE image_cleanups FORCE ROW LEVEL SECURITY;
CREATE POLICY image_cleanups_tenant_policy ON image_cleanups USING (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
) WITH CHECK (
    organization_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
);
GRANT SELECT, INSERT, UPDATE, DELETE ON image_cleanups TO norix_app;

-- The destinations that hear about every failure hear about this one too.
UPDATE notification_channels SET events = events || '["node.disk_low"]'::jsonb
WHERE events ?& ARRAY['deploy.failed', 'node.down', 'backup.failed', 'job.failed'] AND NOT events ? 'node.disk_low';
