package db_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

type jobFixture struct {
	*adoptFixture
	system *pgxpool.Pool
}

func newJobFixture(t *testing.T) *jobFixture {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	f := &jobFixture{adoptFixture: newAdoptFixture(t)}
	var err error
	f.system, err = db.OpenSystem(f.ctx, os.Getenv("NORIX_TEST_DATABASE_URL"))
	f.must(err)
	t.Cleanup(f.system.Close)
	f.exec(`UPDATE nodes SET status = 'online', docker_socket = TRUE, memory_free_mb = 4096, last_seen_at = NOW() WHERE id = $1::uuid`, f.node)
	return f
}

func (f *jobFixture) save(job db.Job, variables map[string]string) db.Job {
	f.t.Helper()
	if job.ID == "" {
		f.exec1(`SELECT project_id::text, environment_id::text FROM workloads WHERE id = $1::uuid`, []any{f.workload}, &job.ProjectID, &job.EnvironmentID)
	}
	saved, err := db.SaveJob(f.ctx, f.app, f.org, job, variables, db.AuditActor{})
	f.must(err)
	return saved
}

func (f *jobFixture) exec1(sql string, args []any, into ...any) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, sql, args...).Scan(into...))
}

// due moves the next time of a job to a moment ago, as if the clock had arrived there.
func (f *jobFixture) due(job db.Job) {
	f.t.Helper()
	f.exec(`UPDATE scheduled_jobs SET next_at = NOW() - INTERVAL '1 second' WHERE id = $1::uuid`, job.ID)
	_, err := db.RunDueJobs(f.ctx, f.system)
	f.must(err)
}

func (f *jobFixture) runs(job db.Job) []db.JobRun {
	f.t.Helper()
	runs, err := db.ListJobRuns(f.ctx, f.app, f.org, job.ID)
	f.must(err)
	return runs
}

func (f *jobFixture) desired() []db.DesiredJobRun {
	f.t.Helper()
	runs, err := db.ListDesiredJobRuns(f.ctx, f.app, f.org, f.node)
	f.must(err)
	return runs
}

func (f *jobFixture) report(id string, attempt int32, status, reason, message, log string) bool {
	f.t.Helper()
	active, err := db.ApplyJobRun(f.ctx, f.app, f.org, f.node, db.ObservedJobRun{ID: id, Attempt: attempt, Status: status, Reason: reason, Error: message, Log: log, ExitCode: 3})
	f.must(err)
	return active
}

// #482: a job of an app has its image, its variables and its network; the ones of the job win.
func TestJobOfAnApp(t *testing.T) {
	f := newJobFixture(t)
	f.exec(`UPDATE workloads SET image_or_source = 'shop:1', env_vars = '{}' WHERE id = $1::uuid`, f.workload)
	job := f.save(db.Job{Name: "report", WorkloadID: f.workload, Command: "bin/report", Schedule: "0  3 * * *", TimeZone: "Europe/Madrid"}, map[string]string{"MODE": "night", "GONE": "x"})
	if job.Schedule != "0 3 * * *" || job.ConcurrencyPolicy != "forbid" || job.TimeoutSeconds != 3600 || job.NextAt == nil || !slices.Equal(job.Variables, []string{"GONE", "MODE"}) {
		t.Fatalf("job = %+v", job)
	}
	job = f.save(job, map[string]string{"GONE": ""})
	if !slices.Equal(job.Variables, []string{"MODE"}) {
		t.Fatalf("variables = %v", job.Variables)
	}
	f.due(job)
	plan := f.desired()
	if len(plan) != 1 || plan[0].Image != "shop:1" || plan[0].Command != "bin/report" || plan[0].Environment["MODE"] != "night" || plan[0].WorkloadID != f.workload || plan[0].Started {
		t.Fatalf("plan = %+v", plan)
	}
	run := plan[0]
	if !f.report(run.ID, 1, "running", "", "", "one\n") || !f.desired()[0].Started {
		t.Fatal("the run did not start")
	}
	f.report(run.ID, 1, "succeeded", "", "", "one\ntwo\x00\n")
	if f.report(run.ID, 1, "running", "", "", "") {
		t.Fatal("a run that ended started again")
	}
	runs := f.runs(job)
	if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].ScheduledAt == nil || runs[0].FinishedAt == nil || runs[0].ExitCode != 0 || len(f.desired()) != 0 {
		t.Fatalf("runs = %+v", runs)
	}
	whole, err := db.GetJobRun(f.ctx, f.app, f.org, run.ID)
	if err != nil || whole.Log != "one\ntwo\n" {
		t.Fatalf("log = %q %v", whole.Log, err)
	}
	// Without its app, a run says it.
	f.exec(`DELETE FROM workloads WHERE id = $1::uuid`, f.workload)
	f.due(job)
	if last := f.runs(job)[0]; last.Status != "failed" || last.Reason != "start" || !strings.Contains(last.Error, "deleted") {
		t.Fatalf("without the app = %+v", last)
	}
}

// Two control planes that see the same time, and times that passed while no one was there.
func TestJobRunsOncePerTime(t *testing.T) {
	f := newJobFixture(t)
	job := f.save(db.Job{Name: "often", Image: "alpine", Command: "date", Schedule: "* * * * *", ConcurrencyPolicy: "allow"}, nil)
	f.exec(`UPDATE scheduled_jobs SET next_at = NOW() - INTERVAL '3 hours' WHERE id = $1::uuid`, job.ID)
	var wait sync.WaitGroup
	for range 8 {
		wait.Go(func() {
			if _, err := db.RunDueJobs(f.ctx, f.system); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if runs := f.runs(job); len(runs) != 1 {
		t.Fatalf("%d runs", len(runs))
	}
	// The leader that wrote the run died before it changed next_at in another place: the time is unique.
	f.exec(`UPDATE scheduled_jobs SET next_at = (SELECT scheduled_at FROM job_runs WHERE job_id = $1::uuid) WHERE id = $1::uuid`, job.ID)
	if _, err := db.RunDueJobs(f.ctx, f.system); err != nil {
		t.Fatal(err)
	}
	if runs := f.runs(job); len(runs) != 1 {
		t.Fatalf("%d runs of the same time", len(runs))
	}
	job.Paused = true
	if job = f.save(job, nil); job.NextAt != nil {
		t.Fatalf("paused and next at %v", job.NextAt)
	}
}

func TestJobThatIsStillRunning(t *testing.T) {
	f := newJobFixture(t)
	for policy, want := range map[string][]string{"forbid": {"running"}, "allow": {"pending", "running"}, "replace": {"pending", "failed"}} {
		job := f.save(db.Job{Name: policy, Image: "alpine", Command: "sleep 100", Schedule: "0 0 1 1 *", ConcurrencyPolicy: policy}, nil)
		f.due(job)
		first := f.runs(job)[0]
		f.report(first.ID, 1, "running", "", "", "")
		f.due(job)
		var got []string
		for _, run := range f.runs(job) {
			got = append(got, run.Status)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", policy, got, want)
		}
		if active := f.report(first.ID, 1, "running", "", "", ""); active == (policy == "replace") {
			t.Errorf("%s: the first run is active: %v", policy, active)
		}
		_, err := db.RunJob(f.ctx, f.app, f.org, job.ID, db.AuditActor{})
		if refused := errors.Is(err, db.ErrJob); refused != (policy == "forbid") {
			t.Errorf("%s, by hand: %v", policy, err)
		}
		f.must(db.DeleteJob(f.ctx, f.app, f.org, job.ID, db.AuditActor{}))
	}
	if left := f.desired(); len(left) != 0 {
		t.Fatalf("runs of deleted jobs: %+v", left)
	}
}

func TestJobTriesAgain(t *testing.T) {
	f := newJobFixture(t)
	f.exec(`INSERT INTO notification_channels (organization_id, name, kind, target_ciphertext, target_nonce, events)
		VALUES ($1::uuid, 'all', 'webhook', 'x', 'x', '["job.failed"]')`, f.org)
	notified := func() (count int) {
		f.exec1(`SELECT count(*) FROM notification_outbox WHERE organization_id = $1::uuid AND event_kind = 'job.failed'`, []any{f.org}, &count)
		return count
	}
	job := f.save(db.Job{Name: "flaky", Image: "alpine", Command: "exit 3", Schedule: "0 0 1 1 *", MaxRetries: 1}, nil)
	f.due(job)
	id := f.runs(job)[0].ID
	f.report(id, 1, "running", "", "", "")
	f.report(id, 1, "failed", "exit", "it ended with code 3", "first")
	if run := f.runs(job)[0]; run.Status != "pending" || run.Attempt != 2 || len(f.desired()) != 0 || notified() != 0 {
		t.Fatalf("after the first failure = %+v", run)
	}
	if f.report(id, 1, "failed", "exit", "again", "") {
		t.Fatal("the report of the first attempt counted for the second one")
	}
	f.exec(`UPDATE job_runs SET not_before = NOW() WHERE id = $1::uuid`, id)
	_, err := db.RunDueJobs(f.ctx, f.system)
	f.must(err)
	if plan := f.desired(); len(plan) != 1 || plan[0].Attempt != 2 {
		t.Fatalf("second attempt = %+v", plan)
	}
	f.report(id, 2, "failed", "timeout", "it took more than 5 seconds", "second")
	run, err := db.GetJobRun(f.ctx, f.app, f.org, id)
	f.must(err)
	if run.Status != "failed" || run.Reason != "timeout" || run.Log != "first\n--- 1: it ended with code 3 ---\nsecond" || notified() != 1 {
		t.Fatalf("end = %+v, %d notifications", run, notified())
	}
}

// Nobody knows how a run ended when its node leaves: it does not start again.
func TestJobThatIsLost(t *testing.T) {
	f := newJobFixture(t)
	job := f.save(db.Job{Name: "lost", Image: "alpine", Command: "true", Schedule: "0 0 1 1 *", MaxRetries: 3, TimeoutSeconds: 60}, nil)
	f.due(job)
	id := f.runs(job)[0].ID
	f.report(id, 1, "running", "", "", "")
	f.exec(`UPDATE job_runs SET started_at = NOW() - INTERVAL '14 minutes' WHERE id = $1::uuid`, id)
	turn := func() db.JobRun {
		_, err := db.RunDueJobs(f.ctx, f.system)
		f.must(err)
		return f.runs(job)[0]
	}
	if run := turn(); run.Status != "running" {
		t.Fatalf("too soon: %+v", run)
	}
	f.exec(`UPDATE job_runs SET started_at = NOW() - INTERVAL '20 minutes' WHERE id = $1::uuid`, id)
	if run := turn(); run.Status != "failed" || run.Reason != "lost" || run.Attempt != 1 {
		t.Fatalf("lost: %+v", run)
	}
	// An agent that does not know about jobs receives it and says nothing.
	f.due(job)
	if len(f.desired()) != 1 {
		t.Fatal("no plan")
	}
	id = f.runs(job)[0].ID
	f.exec(`UPDATE job_runs SET attempt = 4, sent_at = NOW() - INTERVAL '3 minutes' WHERE id = $1::uuid`, id)
	if run := turn(); run.Status != "failed" || run.Reason != "start" || !strings.Contains(run.Error, "up to date") {
		t.Fatalf("old agent: %+v", run)
	}
}

func TestJobChecks(t *testing.T) {
	f := newJobFixture(t)
	good := db.Job{Name: "x", Image: "alpine", Schedule: "0 3 * * *"}
	f.exec1(`SELECT project_id::text FROM workloads WHERE id = $1::uuid`, []any{f.workload}, &good.ProjectID)
	for want, change := range map[string]func(*db.Job){
		"name":               func(j *db.Job) { j.Name = " " },
		"choose an app":      func(j *db.Job) { j.Image = "" },
		"not both":           func(j *db.Job) { j.WorkloadID = f.workload },
		"image":              func(j *db.Job) { j.Image = "--privileged" },
		"write the command":  func(j *db.Job) { j.Image, j.WorkloadID = "", f.workload },
		"5 fields":           func(j *db.Job) { j.Schedule = "daily" },
		"time zone":          func(j *db.Job) { j.TimeZone = "Local" },
		"\"Mars/Base\"":      func(j *db.Job) { j.TimeZone = "Mars/Base" },
		"up to 3 times":      func(j *db.Job) { j.MaxRetries = 4 },
		"maximum time":       func(j *db.Job) { j.TimeoutSeconds = 86401 },
		"concurrency policy": func(j *db.Job) { j.ConcurrencyPolicy = "maybe" },
	} {
		job := good
		change(&job)
		if _, err := db.SaveJob(f.ctx, f.app, f.org, job, nil, db.AuditActor{}); !errors.Is(err, db.ErrJob) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	saved, err := db.SaveJob(f.ctx, f.app, f.org, good, nil, db.AuditActor{})
	f.must(err)
	if _, err := db.SaveJob(f.ctx, f.app, f.org, good, nil, db.AuditActor{}); !errors.Is(err, db.ErrJob) || !strings.Contains(err.Error(), "already has a job") {
		t.Errorf("same name: %v", err)
	}
	if err := db.DeleteEnvironment(f.ctx, f.app, f.org, saved.EnvironmentID, db.AuditActor{}); err == nil {
		t.Error("the environment of a job was deleted")
	}
	// It would run with less isolation than the app.
	f.exec(`UPDATE workloads SET require_kvm = TRUE WHERE id = $1::uuid`, f.workload)
	job := good
	job.Name, job.Image, job.WorkloadID, job.Command = "vm", "", f.workload, "true"
	if _, err := db.SaveJob(f.ctx, f.app, f.org, job, nil, db.AuditActor{}); !errors.Is(err, db.ErrJob) {
		t.Errorf("app in a micro VM: %v", err)
	}
	if times, err := db.JobTimes("0 0 31 2 *", "UTC", time.Now(), 3); err != nil || len(times) != 0 {
		t.Errorf("31 February = %v %v", times, err)
	}
}

// Where a job is seen outside of its page.
func TestJobInHomeProjectAndTasks(t *testing.T) {
	f := newJobFixture(t)
	job := f.save(db.Job{Name: "report", Image: "alpine", Command: "true", Schedule: "0 0 1 1 *"}, nil)
	state := func() string {
		page, err := db.GetProjectPage(f.ctx, f.app, f.org, job.ProjectID)
		f.must(err)
		for _, item := range page.Resources {
			if item.Kind == "job" && item.ID == job.ID && item.Source == "alpine" {
				return item.Status
			}
		}
		return "missing"
	}
	tasks := func() []db.Task {
		all, err := db.ListTasks(f.ctx, f.app, f.org)
		f.must(err)
		return slices.DeleteFunc(all, func(task db.Task) bool { return task.Kind != "job" })
	}
	if p := f.home().Projects[0]; state() != "active" || p.Resources != 2 || p.Running != 2 || p.Failing != 0 {
		t.Fatalf("new: %s %+v", state(), p)
	}
	// The ones of the schedule are not a task: one every minute would never leave the indicator alone.
	f.due(job)
	if state() != "job_running" || len(tasks()) != 0 {
		t.Fatalf("scheduled: %s %+v", state(), tasks())
	}
	f.report(f.runs(job)[0].ID, 1, "failed", "exit", "it ended with code 3", "")
	if got := f.attention("job")[0]; state() != "failed" || got.ID != job.ID || got.ProjectID != job.ProjectID || got.Detail != "it ended with code 3" || f.home().Projects[0].Failing != 1 {
		t.Fatalf("failed: %s %+v", state(), got)
	}
	run, err := db.RunJob(f.ctx, f.app, f.org, job.ID, db.AuditActor{})
	f.must(err)
	if got := tasks(); len(got) != 1 || got[0].Fail || got[0].Name != "report" || got[0].TargetID != job.ID {
		t.Fatalf("by hand: %+v", got)
	}
	f.attention()
	f.report(run.ID, 1, "failed", "timeout", "it took more than 3600 seconds", "")
	if got := tasks(); len(got) != 1 || !got[0].Fail || got[0].Detail != "it took more than 3600 seconds" {
		t.Fatalf("failed by hand: %+v", got)
	}
	job.Paused = true
	f.save(job, nil)
	f.attention()
	if p := f.home().Projects[0]; state() != "paused" || p.Failing != 0 || p.Running != 1 {
		t.Fatalf("paused: %s %+v", state(), p)
	}
}
