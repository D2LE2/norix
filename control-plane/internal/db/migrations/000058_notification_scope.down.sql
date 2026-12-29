-- What the older version cannot hold goes away. FORCE hides the rows from the owner of the table.
ALTER TABLE notification_channels NO FORCE ROW LEVEL SECURITY;
ALTER TABLE notification_outbox NO FORCE ROW LEVEL SECURITY;
DELETE FROM notification_outbox WHERE project_id IS NULL;
DELETE FROM notification_channels WHERE project_id IS NULL OR kind = 'telegram';
ALTER TABLE notification_channels FORCE ROW LEVEL SECURITY;
ALTER TABLE notification_outbox FORCE ROW LEVEL SECURITY;
ALTER TABLE notification_channels DROP CONSTRAINT IF EXISTS notification_channels_kind_chk;
ALTER TABLE notification_channels ADD CONSTRAINT notification_channels_kind_chk
    CHECK (kind IN ('webhook', 'slack', 'discord', 'email'));
ALTER TABLE notification_channels ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE notification_outbox ALTER COLUMN project_id SET NOT NULL;
