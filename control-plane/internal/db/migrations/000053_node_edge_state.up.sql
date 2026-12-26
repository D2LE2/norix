-- Whether the agent of the node reaches a proxy (#593): '' is not known yet, 'ready' or 'missing'.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS edge_state TEXT NOT NULL DEFAULT ''
    CONSTRAINT nodes_edge_state_chk CHECK (edge_state IN ('', 'ready', 'missing'));

-- A domain that works proves that its server has a proxy: updating Norix must not move it.
UPDATE nodes SET edge_state = 'ready' WHERE id IN (
    SELECT w.assigned_node_id FROM domain_routes d JOIN workloads w ON w.id = d.workload_id WHERE d.status = 'active'
);
