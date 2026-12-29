-- After a rolling update the replaced container keeps its port until the proxy stops using it (#517).
ALTER TABLE workload_replicas
    ADD COLUMN IF NOT EXISTS previous_host_port INTEGER,
    ADD COLUMN IF NOT EXISTS previous_port_until TIMESTAMPTZ;
