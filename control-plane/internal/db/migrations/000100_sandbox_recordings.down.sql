DROP TABLE sandbox_recording_parts;
DROP TABLE sandbox_recordings;
ALTER TABLE nodes DROP COLUMN sandbox_recordings;
-- One that only asks for this has nothing else to say.
DELETE FROM sandbox_policies WHERE record AND isolation = '' AND templates = '[]'::jsonb AND egress_mode = 'open'
    AND hold_addresses = '[]'::jsonb AND hold_credentials = '[]'::jsonb AND hold_commands = '[]'::jsonb;
ALTER TABLE sandbox_policies DROP COLUMN record;
ALTER TABLE sandboxes DROP COLUMN record;
