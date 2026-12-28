-- Scheduled jobs: a container that runs at a time and ends (#482).
CREATE TABLE scheduled_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    environment_id UUID NOT NULL REFERENCES environments(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    -- Its image and its variables. NULL with an empty image: the app was deleted, and the job says so.
    workload_id UUID REFERENCES workloads(id) ON DELETE SET NULL,
    image TEXT NOT NULL DEFAULT '',
    command TEXT NOT NULL DEFAULT '',
    schedule TEXT NOT NULL,
    time_zone TEXT NOT NULL DEFAULT 'UTC',
    concurrency_policy TEXT NOT NULL DEFAULT 'forbid' CHECK (concurrency_policy IN ('forbid', 'allow', 'replace')),
    max_retries INTEGER NOT NULL DEFAULT 0 CHECK (max_retries BETWEEN 0 AND 3),
    timeout_seconds INTEGER NOT NULL DEFAULT 3600 CHECK (timeout_seconds BETWEEN 1 AND 86400),
    -- Encrypted, like the ones of an app.
    env_vars JSONB NOT NULL DEFAULT '{}'::jsonb,
    paused BOOLEAN NOT NULL DEFAULT FALSE,
    next_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (environment_id, name)
);

CREATE INDEX scheduled_jobs_next ON scheduled_jobs (next_at) WHERE next_at IS NOT NULL;
CREATE INDEX scheduled_jobs_project ON scheduled_jobs (project_id);

CREATE TABLE job_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    job_id UUID NOT NULL REFERENCES scheduled_jobs(id) ON DELETE CASCADE,
    -- NULL: a person started it.
    scheduled_at TIMESTAMPTZ,
    attempt INTEGER NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
    reason TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    exit_code INTEGER NOT NULL DEFAULT 0,
    node_id UUID REFERENCES nodes(id) ON DELETE SET NULL,
    -- What the attempts before this one wrote, and what this one has written until now.
    earlier_log TEXT NOT NULL DEFAULT '',
    log TEXT NOT NULL DEFAULT '',
    not_before TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- When the agent received it: one that never starts it does not know about jobs.
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    -- Two control planes cannot start the same time twice.
    UNIQUE (job_id, scheduled_at)
);

CREATE INDEX job_runs_history ON job_runs (job_id, created_at DESC);
CREATE INDEX job_runs_active ON job_runs (node_id) WHERE status IN ('pending', 'running');

DO $$
DECLARE
    name TEXT;
BEGIN
    FOREACH name IN ARRAY ARRAY['scheduled_jobs', 'job_runs'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', name);
        EXECUTE format('CREATE POLICY %I ON %I USING (organization_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)
            WITH CHECK (organization_id = NULLIF(current_setting(''app.current_tenant_id'', true), '''')::uuid)', name || '_tenant_policy', name);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO norix_app', name);
    END LOOP;
END $$;

-- The destinations that hear about every failure hear about this one too.
UPDATE notification_channels SET events = events || '["job.failed"]'::jsonb
WHERE events ?& ARRAY['deploy.failed', 'node.down', 'backup.failed'] AND NOT events ? 'job.failed';
