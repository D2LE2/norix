package db

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the image of the panel has no time zones

	"github.com/D2LE2/norix/control-plane/internal/scheduler"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	jobRunsKept     = 100
	jobLogMax       = 64 << 10
	jobMemoryMB     = 512 // for a job that is not of an app
	jobMaxAtOnce    = 10  // of one job, also with the policy "allow"
	jobRetryWait    = 10 * time.Second
	jobDefaultLimit = 3600
)

// ErrJob says what is wrong with a job. Its text is for the user.
var ErrJob = errors.New("")

var ErrJobNotFound = errors.New("job not found")

var jobVariableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func jobError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrJob}, args...)...)
}

// Job is a container that runs at a time and ends (#482).
type Job struct {
	ID, ProjectID, EnvironmentID, Name, WorkloadID, WorkloadName, Image, Command string
	Schedule, TimeZone, ConcurrencyPolicy                                        string
	MaxRetries, TimeoutSeconds                                                   int32
	Paused                                                                       bool
	Variables                                                                    []string
	NextAt                                                                       *time.Time
	LastRun                                                                      *JobRun
	CreatedAt                                                                    time.Time
}

type JobRun struct {
	ID, JobID, Status, Reason, Error, NodeName string
	ExitCode, Attempt                          int32
	ScheduledAt, StartedAt, FinishedAt         *time.Time
	CreatedAt                                  time.Time
	Log                                        string // only in GetJobRun
}

// jobStateSQL is the state of the job j, with its last run l: running, paused, failed or active.
const (
	jobLastRunSQL = ` LEFT JOIN LATERAL (SELECT * FROM job_runs WHERE job_id = j.id ORDER BY created_at DESC, id LIMIT 1) l ON TRUE`
	jobStateSQL   = `CASE WHEN l.status IN ('pending', 'running') THEN 'job_running' WHEN j.paused THEN 'paused' WHEN l.status = 'failed' THEN 'failed' ELSE 'active' END`
)

// JobTimes returns the next times of a schedule in a place. None when it would never run.
func JobTimes(schedule, zone string, after time.Time, count int) ([]time.Time, error) {
	cron, err := parseCron(schedule)
	if err != nil {
		return nil, jobError("%v", err)
	}
	// "Local" would be the time zone of the panel.
	place, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" {
		return nil, jobError("the time zone %q does not exist: use a name such as Europe/Madrid, or UTC", zone)
	}
	var times []time.Time
	for len(times) < count {
		next, ok := cron.nextIn(after, place)
		if !ok {
			break
		}
		times = append(times, next)
		after = next
	}
	return times, nil
}

func (job *Job) nextTime() error {
	times, err := JobTimes(job.Schedule, job.TimeZone, time.Now(), 1)
	job.NextAt = nil
	if err == nil && !job.Paused && len(times) == 1 {
		job.NextAt = &times[0]
	}
	return err
}

// check fills in what is missing and says what is wrong.
func (job *Job) check() error {
	job.Name, job.Image, job.Command = strings.TrimSpace(job.Name), strings.TrimSpace(job.Image), strings.TrimSpace(job.Command)
	job.Schedule, job.TimeZone = strings.Join(strings.Fields(job.Schedule), " "), strings.TrimSpace(job.TimeZone)
	if job.TimeZone == "" {
		job.TimeZone = "UTC"
	}
	if job.ConcurrencyPolicy == "" {
		job.ConcurrencyPolicy = "forbid"
	}
	if job.TimeoutSeconds == 0 {
		job.TimeoutSeconds = jobDefaultLimit
	}
	switch {
	case job.Name == "" || len(job.Name) > 100:
		return jobError("write a name of up to 100 characters")
	case (job.WorkloadID == "") == (job.Image == ""):
		return jobError("choose an app or write an image, and not both")
	case strings.HasPrefix(job.Image, "-") || strings.ContainsAny(job.Image, " \t\n"):
		return jobError("the image %q is not valid", job.Image)
	case job.WorkloadID != "" && job.Command == "":
		return jobError("write the command: without it, the app would start again")
	case len(job.Command) > 8000:
		return jobError("the command is too long: put it in a file of the app")
	case !slices.Contains([]string{"forbid", "allow", "replace"}, job.ConcurrencyPolicy):
		return jobError("the concurrency policy is forbid, allow or replace")
	case job.MaxRetries < 0 || job.MaxRetries > 3:
		return jobError("it can try again up to 3 times")
	case job.TimeoutSeconds < 1 || job.TimeoutSeconds > 86400:
		return jobError("the maximum time is from 1 second to 24 hours")
	}
	return job.nextTime()
}

// checkJobApp says why an app cannot lend its image. A job of an app that asks for a micro VM would run
// with less isolation than the app.
func checkJobApp(ctx context.Context, tx pgx.Tx, job Job) error {
	if job.WorkloadID == "" {
		return nil
	}
	var usable bool
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(runtime, ''), 'container') = 'container' AND NOT require_kvm FROM workloads
		WHERE id = $1::uuid AND environment_id = $2::uuid AND status <> 'deleting'`, job.WorkloadID, job.EnvironmentID).Scan(&usable)
	if errors.Is(err, pgx.ErrNoRows) {
		return jobError("this app is not in the environment of the job")
	}
	if err == nil && !usable {
		return jobError("only an app in a container can be used")
	}
	return err
}

const jobRunColumns = `r.id::text, r.job_id::text, r.status, r.reason, r.error, COALESCE(n.name, ''), r.exit_code, r.attempt,
	r.scheduled_at, r.started_at, r.finished_at, r.created_at`

func scanJobRun(row pgx.Row) (run JobRun, err error) {
	err = row.Scan(&run.ID, &run.JobID, &run.Status, &run.Reason, &run.Error, &run.NodeName, &run.ExitCode, &run.Attempt,
		&run.ScheduledAt, &run.StartedAt, &run.FinishedAt, &run.CreatedAt)
	return run, err
}

// listJobs returns the jobs of a project, one job, or all of them.
func listJobs(ctx context.Context, tx pgx.Tx, projectID, jobID string) ([]Job, error) {
	rows, err := tx.Query(ctx, `
		SELECT j.id::text, j.project_id::text, j.environment_id::text, j.name, COALESCE(j.workload_id::text, ''), COALESCE(w.name, ''),
		       j.image, j.command, j.schedule, j.time_zone, j.concurrency_policy, j.max_retries, j.timeout_seconds, j.paused,
		       j.env_vars::text, j.next_at, j.created_at
		FROM scheduled_jobs j LEFT JOIN workloads w ON w.id = j.workload_id
		WHERE ($1 = '' OR j.project_id::text = $1) AND ($2 = '' OR j.id::text = $2)
		ORDER BY j.name, j.id`, projectID, jobID)
	if err != nil {
		return nil, err
	}
	jobs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (job Job, err error) {
		var env string
		if err := row.Scan(&job.ID, &job.ProjectID, &job.EnvironmentID, &job.Name, &job.WorkloadID, &job.WorkloadName,
			&job.Image, &job.Command, &job.Schedule, &job.TimeZone, &job.ConcurrencyPolicy, &job.MaxRetries, &job.TimeoutSeconds, &job.Paused,
			&env, &job.NextAt, &job.CreatedAt); err != nil {
			return job, err
		}
		values, err := decodeEnvironmentJSON(env)
		if err != nil {
			values = nil // saved with another key: the run says it
		}
		job.Variables = slices.Sorted(maps.Keys(values))
		return job, nil
	})
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `
		SELECT DISTINCT ON (r.job_id) `+jobRunColumns+`
		FROM job_runs r JOIN scheduled_jobs j ON j.id = r.job_id LEFT JOIN nodes n ON n.id = r.node_id
		WHERE ($1 = '' OR j.project_id::text = $1) AND ($2 = '' OR j.id::text = $2)
		ORDER BY r.job_id, r.created_at DESC, r.id`, projectID, jobID)
	if err != nil {
		return nil, err
	}
	runs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (JobRun, error) { return scanJobRun(row) })
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if i := slices.IndexFunc(jobs, func(job Job) bool { return job.ID == run.JobID }); i >= 0 {
			jobs[i].LastRun = &run
		}
	}
	return jobs, nil
}

func ListJobs(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (jobs []Job, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		jobs, err = listJobs(ctx, tx, projectID, "")
		return err
	})
	return jobs, err
}

func getJob(ctx context.Context, tx pgx.Tx, id string) (Job, error) {
	if id == "" {
		return Job{}, ErrJobNotFound
	}
	jobs, err := listJobs(ctx, tx, "", id)
	if err == nil && len(jobs) == 0 {
		err = ErrJobNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return jobs[0], nil
}

func GetJob(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (job Job, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		job, err = getJob(ctx, tx, id)
		return err
	})
	return job, err
}

// SaveJob creates a job, or changes the one with its id. In variables, an empty value deletes.
func SaveJob(ctx context.Context, pool *pgxpool.Pool, tenantID string, job Job, variables map[string]string, actor AuditActor) (saved Job, err error) {
	if err := job.check(); err != nil {
		return saved, err
	}
	for name := range variables {
		if !jobVariableName.MatchString(name) {
			return saved, jobError("the variable %q is not valid: use letters, numbers and _, and do not start with a number", name)
		}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		env, action := map[string]string{}, "job.created"
		if job.ID != "" {
			action = "job.updated"
			var stored string
			err := tx.QueryRow(ctx, `
				SELECT project_id::text, environment_id::text, env_vars::text FROM scheduled_jobs WHERE id::text = $1 FOR UPDATE`, job.ID).
				Scan(&job.ProjectID, &job.EnvironmentID, &stored)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrJobNotFound
			}
			if err != nil {
				return err
			}
			if env, err = decodeEnvironmentJSON(stored); err != nil {
				if len(variables) > 0 {
					return jobError("the variables of this job were saved with another key of the panel: delete the job and create it again")
				}
			}
		} else if job.EnvironmentID, err = ResolveWorkloadEnvironmentID(ctx, tx, job.ProjectID, job.EnvironmentID, ""); err != nil {
			return err
		}
		if err := checkJobApp(ctx, tx, job); err != nil {
			return err
		}
		for name, value := range variables {
			env[name] = value
			if value == "" {
				delete(env, name)
			}
		}
		encoded, err := encodeEnvironmentJSON(env)
		if err != nil {
			return err
		}
		if job.ID == "" {
			err = tx.QueryRow(ctx, `
				INSERT INTO scheduled_jobs (organization_id, project_id, environment_id, name, workload_id, image, command, schedule, time_zone,
					concurrency_policy, max_retries, timeout_seconds, paused, next_at, env_vars)
				VALUES ($1::uuid, $2::uuid, $3::uuid, $4, NULLIF($5, '')::uuid, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::jsonb)
				RETURNING id::text`, tenantID, job.ProjectID, job.EnvironmentID, job.Name, job.WorkloadID, job.Image, job.Command, job.Schedule, job.TimeZone,
				job.ConcurrencyPolicy, job.MaxRetries, job.TimeoutSeconds, job.Paused, job.NextAt, string(encoded)).Scan(&job.ID)
		} else {
			_, err = tx.Exec(ctx, `
				UPDATE scheduled_jobs SET name = $2, workload_id = NULLIF($3, '')::uuid, image = $4, command = $5, schedule = $6, time_zone = $7,
					concurrency_policy = $8, max_retries = $9, timeout_seconds = $10, paused = $11, next_at = $12,
					env_vars = CASE WHEN $14 THEN $13::jsonb ELSE env_vars END, updated_at = NOW()
				WHERE id = $1::uuid`, job.ID, job.Name, job.WorkloadID, job.Image, job.Command, job.Schedule, job.TimeZone,
				job.ConcurrencyPolicy, job.MaxRetries, job.TimeoutSeconds, job.Paused, job.NextAt, string(encoded), len(variables) > 0)
		}
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return jobError("this environment already has a job called %q", job.Name)
		}
		if err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, tenantID, action, "job", job.ID, actor, map[string]string{"name": job.Name, "schedule": job.Schedule, "paused": fmt.Sprint(job.Paused)}); err != nil {
			return err
		}
		saved, err = getJob(ctx, tx, job.ID)
		return err
	})
	return saved, err
}

// DeleteJob also deletes its history. The agent removes a container that is still running.
func DeleteJob(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `DELETE FROM scheduled_jobs WHERE id::text = $1 RETURNING name`, id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrJobNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "job.deleted", "job", id, actor, map[string]string{"name": name})
	})
}

func ListJobRuns(ctx context.Context, pool *pgxpool.Pool, tenantID, jobID string) (runs []JobRun, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := getJob(ctx, tx, jobID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+jobRunColumns+` FROM job_runs r LEFT JOIN nodes n ON n.id = r.node_id
			WHERE r.job_id = $1::uuid ORDER BY r.created_at DESC, r.id LIMIT $2`, jobID, jobRunsKept)
		if err != nil {
			return err
		}
		runs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (JobRun, error) { return scanJobRun(row) })
		return err
	})
	return runs, err
}

// GetJobRun is one run, with what it wrote.
func GetJobRun(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (run JobRun, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		run, err = scanJobRun(tx.QueryRow(ctx, `SELECT `+jobRunColumns+` FROM job_runs r LEFT JOIN nodes n ON n.id = r.node_id WHERE r.id::text = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrJobNotFound
		}
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT earlier_log || log FROM job_runs WHERE id = $1::uuid`, run.ID).Scan(&run.Log)
	})
	return run, err
}

// RunJob starts a job now, also when it is paused.
func RunJob(ctx context.Context, pool *pgxpool.Pool, tenantID, jobID string, actor AuditActor) (JobRun, error) {
	var id string
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM scheduled_jobs WHERE id::text = $1 FOR UPDATE`, jobID); err != nil {
			return err
		}
		job, err := getJob(ctx, tx, jobID)
		if err != nil {
			return err
		}
		if id, err = createJobRun(ctx, tx, tenantID, job, nil); err != nil {
			return err
		}
		if id == "" {
			return jobError("it is already running: wait until it ends")
		}
		return writeAudit(ctx, tx, tenantID, "job.run", "job", jobID, actor, map[string]string{"run_id": id})
	}); err != nil {
		return JobRun{}, err
	}
	if _, err := placeJobRuns(ctx, pool, tenantID); err != nil {
		return JobRun{}, err
	}
	return GetJobRun(ctx, pool, tenantID, id)
}

// createJobRun returns no id when this time is lost, because the previous run has not ended. The caller has
// locked the job.
func createJobRun(ctx context.Context, tx pgx.Tx, tenantID string, job Job, scheduledAt *time.Time) (id string, err error) {
	var active int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM job_runs WHERE job_id = $1::uuid AND status IN ('pending', 'running')`, job.ID).Scan(&active); err != nil {
		return "", err
	}
	switch {
	case active >= jobMaxAtOnce, active > 0 && job.ConcurrencyPolicy == "forbid":
		return "", nil
	case active > 0 && job.ConcurrencyPolicy == "replace":
		// The agent removes the container of a run that is not in its list any more.
		if _, err := tx.Exec(ctx, `
			UPDATE job_runs SET status = 'failed', reason = 'replaced', error = 'the next run stopped it', finished_at = NOW()
			WHERE job_id = $1::uuid AND status IN ('pending', 'running')`, job.ID); err != nil {
			return "", err
		}
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO job_runs (organization_id, job_id, scheduled_at) VALUES ($1::uuid, $2::uuid, $3)
		ON CONFLICT (job_id, scheduled_at) DO NOTHING RETURNING id::text`, tenantID, job.ID, scheduledAt).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// RunDueJobs is the turn of the control plane. It returns the nodes that have something new to do.
func RunDueJobs(ctx context.Context, systemPool *pgxpool.Pool) (nodes []string, err error) {
	// Only the organizations with something to do: this runs every few seconds.
	rows, err := systemPool.Query(ctx, `
		SELECT organization_id::text FROM scheduled_jobs WHERE next_at <= NOW()
		UNION SELECT organization_id::text FROM job_runs WHERE status IN ('pending', 'running')`)
	if err != nil {
		return nil, err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var failures []error
	for _, tenant := range tenants {
		if err := withTenantTx(ctx, systemPool, tenant, func(tx pgx.Tx) error {
			if err := startDueJobs(ctx, tx, tenant); err != nil {
				return err
			}
			return endLostJobRuns(ctx, tx, tenant)
		}); err != nil {
			failures = append(failures, fmt.Errorf("jobs of %s: %w", tenant, err))
			continue
		}
		placed, err := placeJobRuns(ctx, systemPool, tenant)
		if err != nil {
			failures = append(failures, fmt.Errorf("place the jobs of %s: %w", tenant, err))
		}
		nodes = append(nodes, placed...)
	}
	return nodes, errors.Join(failures...)
}

// startDueJobs gives one run for each time, also when two control planes do it: the lock, next_at and the
// unique time decide. Times that passed while the control plane was off count once.
func startDueJobs(ctx context.Context, tx pgx.Tx, tenantID string) error {
	rows, err := tx.Query(ctx, `
		SELECT id::text, schedule, time_zone, concurrency_policy, next_at FROM scheduled_jobs
		WHERE organization_id = $1::uuid AND next_at <= NOW() ORDER BY next_at FOR UPDATE SKIP LOCKED`, tenantID)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (job Job, err error) {
		return job, row.Scan(&job.ID, &job.Schedule, &job.TimeZone, &job.ConcurrencyPolicy, &job.NextAt)
	})
	if err != nil {
		return err
	}
	for _, job := range due {
		if _, err := createJobRun(ctx, tx, tenantID, job, job.NextAt); err != nil {
			return err
		}
		if err := job.nextTime(); err != nil && !errors.Is(err, ErrJob) {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE scheduled_jobs SET next_at = $2 WHERE id = $1::uuid`, job.ID, job.NextAt); err != nil {
			return err
		}
	}
	return nil
}

func endLostJobRuns(ctx context.Context, tx pgx.Tx, tenantID string) error {
	// The agent stops a run in time. Later than this, nobody is watching it.
	rows, err := tx.Query(ctx, `
		SELECT r.id::text, r.attempt, r.status = 'running' FROM job_runs r JOIN scheduled_jobs j ON j.id = r.job_id
		WHERE r.organization_id = $1::uuid AND (
			r.status = 'pending' AND r.sent_at < NOW() - INTERVAL '`+managedOperationStart+`'
			OR r.status = 'pending' AND r.node_id IS NOT NULL AND r.not_before < NOW() - INTERVAL '10 minutes'
			OR r.status = 'running' AND (r.node_id IS NULL OR r.started_at + make_interval(secs => j.timeout_seconds) < NOW() - INTERVAL '15 minutes'))`, tenantID)
	if err != nil {
		return err
	}
	type lost struct {
		id      string
		attempt int32
		running bool
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item lost, err error) {
		return item, row.Scan(&item.id, &item.attempt, &item.running)
	})
	if err != nil {
		return err
	}
	for _, item := range items {
		end := ObservedJobRun{ID: item.id, Attempt: item.attempt, Status: "failed", Reason: "start",
			Error: "its node did not start it: check that it is connected and that its agent is up to date"}
		if item.running {
			end.Reason, end.Error = "lost", "its node lost the connection, and nobody knows how it ended"
		}
		if err := finishJobRun(ctx, tx, tenantID, end); err != nil {
			return err
		}
	}
	return nil
}

type jobPlace struct {
	runID, workloadID, sourceKind, image, status string
	attempt                                      int32
	memoryMB                                     int64
	zone, node                                   string
}

// placeJobRuns chooses the node of the new runs, and returns the nodes that it has chosen.
func placeJobRuns(ctx context.Context, pool *pgxpool.Pool, tenantID string) (nodes []string, err error) {
	var waiting []jobPlace
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT r.id::text, r.attempt, COALESCE(w.id::text, ''), COALESCE(w.source_kind, ''), COALESCE(w.image_or_source, j.image), COALESCE(w.status, ''),
			       COALESCE(w.memory_limit_mb, $2), COALESCE(w.preferred_zone, ''),
			       COALESCE((SELECT n.id::text FROM workload_replicas wr JOIN nodes n ON n.id = wr.assigned_node_id
			                 WHERE wr.workload_id = w.id AND n.status = 'online' ORDER BY wr.replica_index LIMIT 1), '')
			FROM job_runs r JOIN scheduled_jobs j ON j.id = r.job_id LEFT JOIN workloads w ON w.id = j.workload_id
			WHERE r.organization_id = $1::uuid AND r.status = 'pending' AND r.node_id IS NULL ORDER BY r.created_at LIMIT 100`, tenantID, jobMemoryMB)
		if err != nil {
			return err
		}
		waiting, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (p jobPlace, err error) {
			return p, row.Scan(&p.runID, &p.attempt, &p.workloadID, &p.sourceKind, &p.image, &p.status, &p.memoryMB, &p.zone, &p.node)
		})
		return err
	}); err != nil {
		return nil, err
	}
	for _, run := range waiting {
		reason := ""
		switch {
		case run.image == "":
			reason = "its app was deleted: choose another one, or an image"
		case run.status == "deleting":
			reason = "its app is being deleted"
		case run.image == "pending-build":
			reason = "its app has not been built yet: deploy it first"
		case run.node != "":
			// Next to the app: the image is there.
		case run.sourceKind == "git" && RegistryHost() == "":
			reason = "the node with the image of its app is not connected"
		default:
			node, err := PickScheduledNode(ctx, pool, tenantID, scheduler.Request{MemoryLimitMB: run.memoryMB, Strategy: "spread", PreferredZone: run.zone, PreferRemote: true})
			if err != nil {
				reason = err.Error()
			}
			run.node = node.ID
		}
		if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			if reason != "" {
				return finishJobRun(ctx, tx, tenantID, ObservedJobRun{ID: run.runID, Attempt: run.attempt, Status: "failed", Reason: "start", Error: reason})
			}
			_, err := tx.Exec(ctx, `UPDATE job_runs SET node_id = $2::uuid WHERE id = $1::uuid AND status = 'pending' AND node_id IS NULL`, run.runID, run.node)
			return err
		}); err != nil {
			return nodes, err
		}
		if reason == "" {
			nodes = append(nodes, run.node)
		}
	}
	return nodes, nil
}

// DesiredJobRun is a run for the agent of its node.
type DesiredJobRun struct {
	ID, WorkloadID, ProjectID, NetworkName, Image, Command string
	Attempt, CPUShares, TimeoutSeconds                     int32
	MemoryLimitMB                                          int64
	Started                                                bool
	Environment                                            map[string]string
}

func ListDesiredJobRuns(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (out []DesiredJobRun, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		type item struct {
			run                    DesiredJobRun
			env, appEnv, teamID    string
			environmentID, imageOf string
		}
		// Not while the image of the app is being replaced: with the app deleted, there is nothing to run.
		rows, err := tx.Query(ctx, `
			SELECT r.id::text, r.attempt, r.status = 'running', COALESCE(w.id::text, ''), j.project_id::text, j.environment_id::text,
			       `+environmentNetworkSQL+`, COALESCE(w.image_or_source, j.image), j.command, j.env_vars::text, COALESCE(w.env_vars::text, '{}'),
			       COALESCE(p.team_id::text, ''), COALESCE(w.memory_limit_mb, $2), COALESCE(w.cpu_shares, 1024), j.timeout_seconds
			FROM job_runs r JOIN scheduled_jobs j ON j.id = r.job_id JOIN projects p ON p.id = j.project_id JOIN environments e ON e.id = j.environment_id
			LEFT JOIN workloads w ON w.id = j.workload_id
			WHERE r.node_id = $1::uuid AND (r.status = 'running' OR r.status = 'pending' AND r.not_before <= NOW())
			ORDER BY r.created_at`, nodeID, jobMemoryMB)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (i item, err error) {
			return i, row.Scan(&i.run.ID, &i.run.Attempt, &i.run.Started, &i.run.WorkloadID, &i.run.ProjectID, &i.environmentID,
				&i.run.NetworkName, &i.run.Image, &i.run.Command, &i.env, &i.appEnv, &i.teamID, &i.run.MemoryLimitMB, &i.run.CPUShares, &i.run.TimeoutSeconds)
		})
		if err != nil || len(items) == 0 {
			return err
		}
		waiting := []string{}
		for _, i := range items {
			if !i.run.Started {
				i.run.Environment, err = jobEnvironment(ctx, tx, tenantID, i.run, i.environmentID, i.teamID, i.env, i.appEnv)
				if err == nil {
					i.run.Environment, _, err = fillExternalSecrets(ctx, pool, tx, tenantID, i.run.ProjectID, i.run.Environment, secretValueAge, tellNode(nodeID))
				}
				if errors.Is(err, errSecretsOnTheirWay) {
					waiting = append(waiting, i.run.ID)
					continue
				}
				if err != nil {
					var unreadable *VariablesError
					if !errors.As(err, &unreadable) && !errors.Is(err, ErrJob) {
						return err
					}
					if err := finishJobRun(ctx, tx, tenantID, ObservedJobRun{ID: i.run.ID, Attempt: i.run.Attempt, Status: "failed", Reason: "start", Error: err.Error()}); err != nil {
						return err
					}
					continue
				}
			}
			out = append(out, i.run)
		}
		_, err = tx.Exec(ctx, `
			UPDATE job_runs SET sent_at = NOW() WHERE node_id = $1::uuid AND status = 'pending' AND not_before <= NOW() AND sent_at IS NULL AND id::text <> ALL($2)`, nodeID, waiting)
		return err
	})
	return out, err
}

// jobEnvironment has the variables of the app and, on top, the ones of the job.
func jobEnvironment(ctx context.Context, tx pgx.Tx, tenantID string, run DesiredJobRun, environmentID, teamID, env, appEnv string) (map[string]string, error) {
	own, err := decodeEnvironmentJSON(env)
	if err != nil {
		return nil, jobError("its variables were saved with another key of the panel")
	}
	if run.WorkloadID == "" {
		return own, nil
	}
	values, err := decodeEnvironmentJSON(appEnv)
	if err != nil {
		return nil, jobError("the variables of its app were saved with another key of the panel")
	}
	if teamID == "" {
		if teamID, err = TeamIDForProjectTx(ctx, tx, tenantID, run.ProjectID); err != nil {
			return nil, err
		}
	}
	resolved, err := ResolveWorkloadEnv(ctx, tx, ResolveWorkloadEnvInput{
		OrganizationID: tenantID, TeamID: teamID, ProjectID: run.ProjectID, EnvironmentID: environmentID, WorkloadID: run.WorkloadID, WorkloadEnv: values,
	})
	if err != nil {
		return nil, err
	}
	resolved = maps.Clone(resolved)
	if resolved == nil {
		return own, nil
	}
	maps.Copy(resolved, own)
	return resolved, nil
}

// ObservedJobRun is what the agent says about one attempt.
type ObservedJobRun struct {
	ID, Status, Reason, Error, Log string
	Attempt, ExitCode              int32
}

// ApplyJobRun stores the report of the agent. It changes nothing when that attempt is not of this node or has
// already ended, so that the agent can repeat it. Then active is false, and the agent must not start it.
func ApplyJobRun(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, observed ObservedJobRun) (active bool, err error) {
	observed.Log = cleanLog(observed.Log)
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE job_runs SET status = 'running', started_at = COALESCE(started_at, NOW()), log = $4
			WHERE id::text = $1 AND node_id = $2::uuid AND attempt = $3 AND status IN ('pending', 'running')`,
			observed.ID, nodeID, observed.Attempt, observed.Log)
		active = err == nil && tag.RowsAffected() > 0
		if !active || observed.Status == "running" {
			return err
		}
		return finishJobRun(ctx, tx, tenantID, observed)
	})
	return active && err == nil, err
}

// cleanLog keeps the end, in a form that PostgreSQL accepts.
func cleanLog(text string) string {
	text = strings.ReplaceAll(text, "\x00", "")
	if len(text) > jobLogMax {
		text = text[len(text)-jobLogMax:]
	}
	return strings.ToValidUTF8(text, "")
}

// finishJobRun ends an attempt. After a failure it queues the next one, if there are any left. A run that was
// lost does not start again: it may have done its work.
func finishJobRun(ctx context.Context, tx pgx.Tx, tenantID string, end ObservedJobRun) error {
	if end.Status == "succeeded" {
		end.Reason, end.Error, end.ExitCode = "", "", 0
	} else {
		end.Status = "failed"
		if !slices.Contains([]string{"exit", "timeout", "start", "lost"}, end.Reason) {
			end.Reason = "exit"
		}
	}
	end.Error = strings.ToValidUTF8(truncate(strings.ReplaceAll(end.Error, "\x00", ""), 1000), "")
	var jobID, name, projectID, projectName string
	var retries int32
	var scheduled bool
	err := tx.QueryRow(ctx, `
		UPDATE job_runs r SET status = $3, reason = $4, error = $5, exit_code = $6, finished_at = NOW()
		FROM scheduled_jobs j JOIN projects p ON p.id = j.project_id
		WHERE r.id = $1::uuid AND r.attempt = $2 AND r.status IN ('pending', 'running') AND j.id = r.job_id
		RETURNING j.id::text, j.name, p.id::text, p.name, j.max_retries, r.scheduled_at IS NOT NULL`,
		end.ID, end.Attempt, end.Status, end.Reason, end.Error, end.ExitCode).Scan(&jobID, &name, &projectID, &projectName, &retries, &scheduled)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if end.Status == "failed" && end.Reason != "lost" && end.Attempt <= retries {
		_, err := tx.Exec(ctx, `
			UPDATE job_runs SET status = 'pending', attempt = attempt + 1, node_id = NULL, sent_at = NULL, started_at = NULL, finished_at = NULL,
				not_before = NOW() + make_interval(secs => $2), log = '',
				earlier_log = earlier_log || log || CASE WHEN log = '' OR log LIKE E'%\n' THEN '' ELSE E'\n' END || '--- ' || attempt || ': ' || error || E' ---\n'
			WHERE id = $1::uuid`, end.ID, float64(end.Attempt)*jobRetryWait.Seconds())
		return err
	}
	if end.Status == "failed" && scheduled {
		message := truncate(fmt.Sprintf("the job %s failed: %s", name, end.Error), 300)
		if err := EnqueueNotification(ctx, tx, tenantID, projectID, "job.failed", "job.failed:"+end.ID, map[string]string{
			"event": "job.failed", "project_id": projectID, "project_name": projectName, "job_id": jobID, "job_name": name,
			"message": strings.ToValidUTF8(message, ""),
		}); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		DELETE FROM job_runs WHERE id IN (
			SELECT id FROM job_runs WHERE job_id = $1::uuid AND status IN ('succeeded', 'failed') ORDER BY created_at DESC, id OFFSET $2)`, jobID, jobRunsKept)
	return err
}
