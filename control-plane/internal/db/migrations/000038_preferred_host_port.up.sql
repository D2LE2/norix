ALTER TABLE workloads
  ADD COLUMN IF NOT EXISTS preferred_host_port INTEGER NOT NULL DEFAULT 0;

COMMENT ON COLUMN workloads.preferred_host_port IS 'Requested host publish port; 0 = auto-allocate (#244)';
