-- Sandboxes on the nodes, with a state of their own (#386).
ALTER TABLE sandboxes
    ADD COLUMN state TEXT NOT NULL DEFAULT 'creating'
        CHECK (state IN ('creating', 'running', 'paused', 'stopping', 'stopped', 'failed', 'expired', 'deleted')),
    ADD COLUMN state_message TEXT NOT NULL DEFAULT '',
    -- Each start is another one: a late report of the one before does not count.
    ADD COLUMN generation BIGINT NOT NULL DEFAULT 1,
    -- NULL: on the server of the panel, as in 1.0.0.
    ADD COLUMN node_id UUID REFERENCES nodes(id) ON DELETE CASCADE,
    ADD COLUMN isolation TEXT NOT NULL DEFAULT 'best-available'
        CHECK (isolation IN ('best-available', 'require-gvisor', 'require-microvm', 'allow-container')),
    ADD COLUMN tier TEXT NOT NULL DEFAULT '',
    ADD COLUMN idle_timeout_seconds INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN last_active_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ADD COLUMN disk_mb INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN egress_allow JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN env_vars JSONB NOT NULL DEFAULT '{}'::jsonb,
    -- Encrypted, as the variables of the apps.
    ADD COLUMN secrets JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN ports JSONB NOT NULL DEFAULT '[]'::jsonb,
    -- What it can reach when its coding agent is installed (#647). NULL: there is nothing to install.
    ADD COLUMN agent_allow JSONB;

UPDATE sandboxes SET tier = 'container', last_active_at = updated_at, state = CASE status
    WHEN 'pending' THEN 'creating' WHEN 'destroyed' THEN 'deleted' WHEN 'expired' THEN 'expired' ELSE 'running' END;
ALTER TABLE sandboxes DROP COLUMN status;
CREATE INDEX sandboxes_node_idx ON sandboxes (node_id) WHERE state NOT IN ('expired', 'deleted');

-- What each node can run (#387): container, gvisor.
ALTER TABLE nodes
    ADD COLUMN sandbox_tiers TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN gvisor_version TEXT NOT NULL DEFAULT '',
    -- It can open the network of a sandbox to some addresses only (#405).
    ADD COLUMN sandbox_network BOOLEAN NOT NULL DEFAULT FALSE;
