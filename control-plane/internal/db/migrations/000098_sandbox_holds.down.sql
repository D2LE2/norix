UPDATE notification_channels SET events = events - 'sandbox.waits';
ALTER TABLE nodes DROP COLUMN sandbox_holds;
DROP TABLE sandbox_holds;
ALTER TABLE sandbox_policies DROP COLUMN hold_addresses, DROP COLUMN hold_credentials, DROP COLUMN hold_commands;
