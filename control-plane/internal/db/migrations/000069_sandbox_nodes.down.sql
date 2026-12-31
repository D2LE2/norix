-- 1.0.0 cannot reach the sandboxes of the nodes.
DELETE FROM sandboxes WHERE node_id IS NOT NULL;
ALTER TABLE sandboxes ADD COLUMN status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready', 'running', 'destroyed', 'expired'));
UPDATE sandboxes SET status = CASE state WHEN 'creating' THEN 'pending' WHEN 'running' THEN 'ready' WHEN 'expired' THEN 'expired' ELSE 'destroyed' END;
ALTER TABLE sandboxes
    DROP COLUMN state, DROP COLUMN state_message, DROP COLUMN generation, DROP COLUMN node_id, DROP COLUMN isolation, DROP COLUMN tier,
    DROP COLUMN idle_timeout_seconds, DROP COLUMN last_active_at, DROP COLUMN disk_mb, DROP COLUMN egress_allow, DROP COLUMN env_vars,
    DROP COLUMN secrets, DROP COLUMN ports, DROP COLUMN agent_allow;
ALTER TABLE nodes DROP COLUMN sandbox_tiers, DROP COLUMN gvisor_version, DROP COLUMN sandbox_network;
