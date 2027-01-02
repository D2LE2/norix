ALTER TABLE nodes DROP COLUMN sandbox_sessions;
ALTER TABLE sandboxes DROP COLUMN session_name, DROP COLUMN session_id;
DROP TABLE sandbox_sessions;
