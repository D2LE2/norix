-- A channel without a project tells about all of them, also about the ones that come later (#310).
ALTER TABLE notification_channels ALTER COLUMN project_id DROP NOT NULL;
ALTER TABLE notification_outbox ALTER COLUMN project_id DROP NOT NULL;
ALTER TABLE notification_channels DROP CONSTRAINT IF EXISTS notification_channels_kind_chk;
ALTER TABLE notification_channels ADD CONSTRAINT notification_channels_kind_chk
    CHECK (kind IN ('webhook', 'slack', 'discord', 'telegram', 'email'));
