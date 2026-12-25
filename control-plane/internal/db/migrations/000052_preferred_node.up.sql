-- The node that the user chose for an application (#574). Removing the node makes it automatic again.
ALTER TABLE workloads ADD COLUMN IF NOT EXISTS preferred_node_id UUID REFERENCES nodes(id) ON DELETE SET NULL;
