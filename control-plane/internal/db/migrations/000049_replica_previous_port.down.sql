ALTER TABLE workload_replicas
    DROP COLUMN IF EXISTS previous_port_until,
    DROP COLUMN IF EXISTS previous_host_port;
