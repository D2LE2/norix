package db_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Who runs when: never more than what the batch and the organization say, and what happens when something fails.
func TestSandboxBatches(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{}
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			files[r.URL.Path] = string(body)
		case http.MethodDelete:
			delete(files, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			fmt.Fprint(w, files[r.URL.Path])
		}
	}))
	defer s3.Close()
	t.Setenv("NORIX_SANDBOX_RUNS", "8")
	stamp := time.Now().Format("150405.000000")
	org, user := seedTenant(t, ctx, pools.admin, "Batches", "batches-"+stamp+"@example.com")
	other, _ := seedTenant(t, ctx, pools.admin, "Others", "others-"+stamp+"@example.com")
	var project string
	must(pools.admin.QueryRow(ctx, `INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'evals') RETURNING id::text`, org).Scan(&project))
	boss := db.AuditActor{UserID: user, Email: "boss@example.com"}
	_, err := pools.admin.Exec(ctx, `UPDATE sandbox_batches SET finished_at = NOW()`) // Of other tests.
	must(err)

	create := func(name string, count int, more db.SandboxBatch) (db.SandboxBatch, error) {
		more.ProjectID, more.Name, more.Template = project, name, "blank"
		if more.Command == nil {
			more.Command = []string{"true"}
		}
		return db.CreateSandboxBatch(ctx, pools.app, org, more, make([]db.SandboxRun, count), []byte(`{"secrets":{"KEY":"very-secret"}}`), boss)
	}
	refused := func(what string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err = create("none", 0, db.SandboxBatch{})
	refused("no items", err, "from 1 to 1000")
	_, err = create("many", 1001, db.SandboxBatch{})
	refused("too many", err, "from 1 to 1000")
	_, err = create("wide", 1, db.SandboxBatch{MaxConcurrency: 51})
	refused("too many at once", err, "between 1 and 50")
	_, err = create("files", 1, db.SandboxBatch{Artifacts: []string{"/root/out"}})
	refused("files without a place", err, "choose one in Backups")
	_, err = db.CreateSandboxBatch(ctx, pools.app, other, db.SandboxBatch{ProjectID: project, Name: "x", Command: []string{"true"}}, make([]db.SandboxRun, 1), nil, boss)
	refused("the project of another organization", err, "does not exist")

	mine := func() (out []db.RunTicket) {
		t.Helper()
		all, err := db.TakeSandboxRuns(ctx, pools.system)
		must(err)
		return all
	}
	summary := func(id string) db.SandboxBatchSummary {
		t.Helper()
		got, err := db.GetSandboxBatch(ctx, pools.app, org, id)
		must(err)
		return got.Summary
	}
	if got := mine(); len(got) != 0 {
		t.Fatalf("without batches: %v", got)
	}

	// One with 100 and one that came later: both go on, and nobody passes the limits.
	large, err := create("large", 100, db.SandboxBatch{MaxConcurrency: 6})
	must(err)
	var saved string
	must(pools.admin.QueryRow(ctx, `SELECT encode(sandbox_ciphertext, 'escape') FROM sandbox_batches WHERE id = $1::uuid`, large.ID).Scan(&saved))
	if strings.Contains(saved, "very-secret") {
		t.Error("its secrets are not encrypted")
	}
	small, err := create("small", 4, db.SandboxBatch{MaxConcurrency: 4})
	must(err)
	tickets := mine()
	count := map[string]int{}
	for _, it := range tickets {
		count[it.BatchID]++
	}
	if len(tickets) != 8 || count[large.ID] != 4 || count[small.ID] != 4 {
		t.Errorf("the first ones: %v", count)
	}
	if again := mine(); len(again) != 0 {
		t.Errorf("more than the limit: %v", again)
	}
	most := 0
	for done := 0; done < 104; {
		if len(tickets) == 0 {
			t.Fatalf("it stopped after %d", done)
		}
		end := db.SandboxRun{State: db.RunSucceeded, Stdout: "ok"}
		if done%10 == 9 {
			end = db.SandboxRun{State: db.RunFailed, ExitCode: 3, Message: "the command ended with 3"}
		}
		must(db.EndSandboxRun(ctx, pools.app, tickets[0], 1, end, nil))
		done++
		tickets = append(tickets[1:], mine()...)
		most = max(most, int(summary(large.ID).Running))
	}
	mine()
	got, err := db.GetSandboxBatch(ctx, pools.app, org, large.ID)
	must(err)
	if s := got.Summary; most > 6 || s.Total != 100 || s.Succeeded+s.Failed != 100 || s.Failed == 0 || got.FinishedAt == nil {
		t.Errorf("at the end, %d at once: %+v", most, got)
	}
	runs, err := db.ListSandboxRuns(ctx, pools.app, org, db.RunsAsked{BatchID: large.ID, After: 90, Limit: 5})
	must(err)
	if len(runs) != 5 || runs[0].Position != 91 || runs[0].Name != "91" || runs[0].FinishedAt == nil {
		t.Errorf("a page: %+v", runs)
	}

	// Attempts, no room, a panel that stopped and a person who cancels.
	t.Setenv("NORIX_BACKUP_S3_BUCKET", "norix")
	t.Setenv("NORIX_BACKUP_S3_ENDPOINT", s3.URL)
	t.Setenv("NORIX_BACKUP_S3_ACCESS_KEY_ID", "a")
	t.Setenv("NORIX_BACKUP_S3_SECRET_ACCESS_KEY", "b")
	batch, err := create("careful", 3, db.SandboxBatch{MaxConcurrency: 2, Attempts: 2, Artifacts: []string{"/root/out"}})
	must(err)
	now := func() {
		t.Helper()
		_, err := pools.admin.Exec(ctx, `UPDATE sandbox_runs SET next_at = NOW() WHERE batch_id = $1::uuid`, batch.ID)
		must(err)
	}
	pair := mine()
	first, second := pair[0], pair[1]
	run, whole, sandbox, _, role, err := db.RunOfBatch(ctx, pools.app, first)
	if err != nil || role != "owner" || !strings.Contains(string(sandbox), "very-secret") || whole.ID != batch.ID || run.Attempt != 1 {
		t.Errorf("all of it: %+v %s %s %v", run, role, sandbox, err)
	}
	kept, err := db.SaveRunFiles(ctx, pools.app, first, strings.NewReader("old"), 3)
	must(err)
	must(db.EndSandboxRun(ctx, pools.app, first, 2, db.SandboxRun{State: db.RunTimeout, Message: "late"}, kept))
	if s := summary(batch.ID); s.Waiting != 2 || s.Timeout != 0 {
		t.Errorf("there is another attempt: %+v", s)
	}
	must(db.WaitSandboxRun(ctx, pools.app, second, "no room", time.Hour))
	if s := summary(batch.ID); s.WaitingFor == "" || s.Waiting != 3 {
		t.Errorf("it waits: %+v", s)
	}
	if third := mine(); len(third) != 1 { // The other two wait.
		t.Fatalf("the third: %v", third)
	} else if ours, err := db.SetRunSandbox(ctx, pools.app, third[0], "box"); err != nil || !ours {
		t.Errorf("its sandbox: %v %v", ours, err)
	}
	now()
	next := mine()
	if len(next) != 1 || next[0].Attempt != 2 {
		t.Fatalf("the second attempt: %v", next)
	}
	kept, err = db.SaveRunFiles(ctx, pools.app, next[0], strings.NewReader("new"), 3)
	must(err)
	must(db.EndSandboxRun(ctx, pools.app, next[0], 2, db.SandboxRun{State: db.RunTimeout, Message: "late"}, kept))
	if s := summary(batch.ID); s.Timeout != 1 {
		t.Errorf("no more attempts: %+v", s)
	}
	content, _, err := db.OpenRunFiles(ctx, pools.app, org, next[0].RunID)
	must(err)
	if data, _ := io.ReadAll(content); string(data) != "new" {
		t.Errorf("its files: %q", data)
	}
	if _, _, err := db.OpenRunFiles(ctx, pools.app, other, next[0].RunID); err == nil {
		t.Error("another organization has its files")
	}

	again := mine() // The one without room: as if it was the first time.
	if len(again) != 1 || again[0].Attempt != 1 {
		t.Fatalf("no room is not an attempt: %v", again)
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_runs SET lease_until = NOW() - INTERVAL '1 second' WHERE id = $1::uuid`, again[0].RunID)
	must(err)
	lost, err := db.LostSandboxRuns(ctx, pools.system)
	if err != nil || len(lost) != 1 || lost[0].RunID != again[0].RunID {
		t.Errorf("a panel that stopped: %v %v", lost, err)
	}
	refused("one that runs", db.DeleteSandboxBatch(ctx, pools.app, org, batch.ID, boss), "cancel it first")
	_, _, err = db.CancelSandboxBatch(ctx, pools.app, other, batch.ID, boss)
	refused("another organization", err, "does not exist")
	cancelled, boxes, err := db.CancelSandboxBatch(ctx, pools.app, org, batch.ID, boss)
	if err != nil || cancelled.Summary.Cancelled != 2 || cancelled.FinishedAt == nil || len(boxes) != 1 || boxes[0] != "box" {
		t.Errorf("cancelled: %+v %v %v", cancelled, boxes, err)
	}
	if gone, err := db.KeepSandboxRuns(ctx, pools.system, again); err != nil || len(gone) != 1 {
		t.Errorf("it is not ours any more: %v %v", gone, err)
	}
	must(db.EndSandboxRun(ctx, pools.app, again[0], 1, db.SandboxRun{State: db.RunSucceeded}, nil))
	if s := summary(batch.ID); s.Succeeded != 0 {
		t.Errorf("one that was cancelled ended well: %+v", s)
	}

	must(db.DeleteSandboxBatch(ctx, pools.app, org, batch.ID, boss))
	must(db.CleanSandboxStore(ctx, pools.app, org))
	if len(files) != 0 {
		t.Errorf("files that nobody has: %v", files)
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_batches SET finished_at = NOW() - INTERVAL '31 days' WHERE id = $1::uuid`, large.ID)
	must(err)
	must(db.CleanSandboxBatches(ctx, pools.system))
	if all, err := db.ListSandboxBatches(ctx, pools.app, org, project); err != nil || len(all) != 1 || all[0].ID != small.ID {
		t.Errorf("after 30 days: %v %v", all, err)
	}
	if all, err := db.ListSandboxBatches(ctx, pools.app, other, ""); err != nil || len(all) != 0 {
		t.Errorf("another organization: %v %v", all, err)
	}
}

// A batch leaves room for the others.
func TestSpareSandbox(t *testing.T) {
	node := db.SandboxNode{ID: "a", Name: "a", Tiers: []string{"container"}, Network: true, Usable: true, FreeMB: 2500, KeepMB: 2000, FreeCPU: 60, KeepCPU: 16}
	ask := db.Sandbox{MemoryMB: 512, CPU: 1, Isolation: db.SandboxAllowContainer}
	if _, _, err := db.ChooseSandboxNode([]db.SandboxNode{node}, ask, false); err != nil {
		t.Errorf("a person: %v", err)
	}
	ask.Spare = true
	if _, _, err := db.ChooseSandboxNode([]db.SandboxNode{node}, ask, false); err != nil && !strings.Contains(err.Error(), "leaves a quarter") || err == nil {
		t.Errorf("a batch: %v", err)
	}
	node.FreeMB = 2512
	if _, _, err := db.ChooseSandboxNode([]db.SandboxNode{node}, ask, false); err != nil {
		t.Errorf("a batch with room: %v", err)
	}
}
