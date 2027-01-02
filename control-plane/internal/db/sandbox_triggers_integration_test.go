package db_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Times, results and what is forgotten. The webhooks are in api/sandbox_triggers_test.go.
func TestSandboxTriggers(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	change := func(query string, args ...any) {
		t.Helper()
		_, err := pools.admin.Exec(ctx, query, args...)
		must(err)
	}
	stamp := time.Now().Format("150405.000000")
	org, user := seedTenant(t, ctx, pools.admin, "Triggers", "triggers-"+stamp+"@example.com")
	other, _ := seedTenant(t, ctx, pools.admin, "Strangers", "strangers-"+stamp+"@example.com")
	boss := db.AuditActor{UserID: user}
	var project string
	must(pools.admin.QueryRow(ctx, `INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'bots') RETURNING id::text`, org).Scan(&project))
	change(`UPDATE sandbox_batches SET finished_at = NOW()`) // Of other tests.
	change(`UPDATE sandbox_triggers SET next_at = NULL`)

	work := db.SandboxBatch{ProjectID: project, Template: "blank", Command: []string{"true"}, Attempts: 2}
	made, secrets, err := db.CreateSandboxTrigger(ctx, pools.app, org, db.SandboxTrigger{Name: "daily", Kind: db.TriggerCron, Schedule: "0  9 * * *", TimeZone: "Europe/Madrid", ResultURL: "https://example.com/done", Batch: work}, []byte("{}"), "", boss)
	must(err)
	if made.NextAt == nil || made.NextAt.Before(time.Now()) || made.Schedule != "0 9 * * *" || secrets.Delivery != "" || secrets.Result == "" || made.Batch.MaxConcurrency != 1 {
		t.Errorf("created: %+v", made)
	}
	if _, _, err := db.CreateSandboxTrigger(ctx, pools.app, org, db.SandboxTrigger{Name: "daily", Kind: db.TriggerWebhook, Batch: work}, nil, "", boss); err == nil || !strings.Contains(err.Error(), "already has") {
		t.Errorf("the same name: %v", err)
	}
	if all, err := db.ListSandboxBatches(ctx, pools.app, org, ""); err != nil || len(all) != 0 {
		t.Errorf("it is not a batch for people: %v %v", all, err)
	}
	if _, _, err := db.CancelSandboxBatch(ctx, pools.app, org, made.BatchID, boss); err == nil {
		t.Error("its batch can be cancelled")
	}

	// The panel was off for three days: one run, and the next one is tomorrow.
	late := time.Now().Add(-72 * time.Hour).Truncate(time.Second)
	change(`UPDATE sandbox_triggers SET next_at = $2 WHERE id = $1::uuid`, made.ID, late)
	if _, triggers, _, err := db.SandboxWorkDue(ctx, pools.system); err != nil || !triggers {
		t.Errorf("it is time: %v %v", triggers, err)
	}
	must(db.FireDueTriggers(ctx, pools.system, pools.app))
	change(`UPDATE sandbox_triggers SET next_at = $2 WHERE id = $1::uuid`, made.ID, late) // Another panel does it too.
	must(db.FireDueTriggers(ctx, pools.system, pools.app))
	runs := func() []db.SandboxRun {
		t.Helper()
		all, err := db.ListSandboxRuns(ctx, pools.app, org, db.RunsAsked{TriggerID: made.ID, Newest: true})
		must(err)
		return all
	}
	if got := runs(); len(got) != 1 || got[0].DeliveryID != "time:"+late.UTC().Format(time.RFC3339) || got[0].Env["NORIX_SCHEDULED_AT"] == "" {
		t.Fatalf("one for the time that passed: %+v", got)
	}
	if all, err := db.ListSandboxTriggers(ctx, pools.app, org, project); err != nil || len(all) != 1 || all[0].NextAt == nil || all[0].NextAt.Before(time.Now()) || all[0].LastAt == nil {
		t.Errorf("the next time: %+v %v", all, err)
	}

	// Its result is sent when there are no more attempts.
	take := func() db.RunTicket {
		t.Helper()
		got, err := db.TakeSandboxRuns(ctx, pools.system)
		must(err)
		if len(got) != 1 {
			t.Fatalf("to run: %v", got)
		}
		return got[0]
	}
	first := take()
	if _, batch, _, _, role, err := db.RunOfBatch(ctx, pools.app, first); err != nil || role != "owner" || batch.ID != made.BatchID {
		t.Errorf("what to run: %+v %v", batch, err)
	}
	must(db.EndSandboxRun(ctx, pools.app, first, 2, db.SandboxRun{State: db.RunFailed}, nil))
	if due, err := db.DueRunResults(ctx, pools.system); err != nil || len(due) != 0 {
		t.Errorf("there is another attempt: %v %v", due, err)
	}
	change(`UPDATE sandbox_runs SET next_at = NOW() WHERE batch_id = $1::uuid`, made.BatchID)
	must(db.EndSandboxRun(ctx, pools.app, take(), 2, db.SandboxRun{State: db.RunSucceeded, Stdout: "done"}, nil))
	for attempt := 1; attempt <= 6; attempt++ {
		due, err := db.DueRunResults(ctx, pools.system)
		must(err)
		if len(due) != 1 || due[0].Attempts != attempt || due[0].Secret != secrets.Result || due[0].Run.Stdout != "done" || due[0].URL == "" {
			t.Fatalf("the message %d: %+v", attempt, due)
		}
		if more, err := db.DueRunResults(ctx, pools.system); err != nil || len(more) != 0 {
			t.Errorf("twice at the same time: %v %v", more, err)
		}
		must(db.EndRunResult(ctx, pools.app, due[0], "it answered 500"))
		want := "waiting"
		if attempt == 6 {
			want = "failed"
		}
		if got := runs()[0]; got.ResultState != want || got.ResultError != "it answered 500" {
			t.Errorf("after %d: %+v", attempt, got)
		}
		change(`UPDATE sandbox_runs SET result_next_at = NOW() WHERE batch_id = $1::uuid`, made.BatchID)
	}
	if due, err := db.DueRunResults(ctx, pools.system); err != nil || len(due) != 0 {
		t.Errorf("it goes on: %v %v", due, err)
	}

	// Another organization, a pause and what is old.
	if _, _, err := db.Deliver(ctx, pools.app, other, made.ID, db.Delivery{ID: "x"}); err == nil {
		t.Error("another organization can use it")
	}
	if _, err := db.PauseSandboxTrigger(ctx, pools.app, other, made.ID, true, boss); err == nil {
		t.Error("another organization can pause it")
	}
	if paused, err := db.PauseSandboxTrigger(ctx, pools.app, org, made.ID, true, boss); err != nil || paused.NextAt != nil {
		t.Errorf("paused: %+v %v", paused, err)
	}
	if _, _, err := db.Deliver(ctx, pools.app, org, made.ID, db.Delivery{ID: "x"}); !errors.Is(err, db.ErrTriggerPaused) {
		t.Errorf("paused: %v", err)
	}
	if back, err := db.PauseSandboxTrigger(ctx, pools.app, org, made.ID, false, boss); err != nil || back.NextAt == nil {
		t.Errorf("again: %+v %v", back, err)
	}
	change(`UPDATE sandbox_runs SET position = position - 1000 WHERE batch_id = $1::uuid`, made.BatchID)
	_, fresh, err := db.Deliver(ctx, pools.app, org, made.ID, db.Delivery{ID: "y", Input: []byte("{}")})
	if err != nil || !fresh {
		t.Errorf("a new one: %v", err)
	}
	change(`UPDATE sandbox_runs SET position = 1000 WHERE batch_id = $1::uuid AND delivery_id = 'y'`, made.BatchID)
	must(db.CleanSandboxBatches(ctx, pools.system))
	if got := runs(); len(got) != 2 || got[1].Stdout != "" || got[1].DeliveryID == "" {
		t.Errorf("one that is old: %+v", got)
	}
	change(`UPDATE sandbox_runs SET finished_at = NOW() - INTERVAL '31 days' WHERE batch_id = $1::uuid AND finished_at IS NOT NULL`, made.BatchID)
	must(db.CleanSandboxBatches(ctx, pools.system))
	if got := runs(); len(got) != 1 || got[0].DeliveryID != "y" {
		t.Errorf("after 30 days: %+v", got)
	}
	if _, err := db.DeleteSandboxTrigger(ctx, pools.app, other, made.ID, boss); err == nil {
		t.Error("another organization can delete it")
	}
	_, err = db.DeleteSandboxTrigger(ctx, pools.app, org, made.ID, boss)
	must(err)
	if all, err := db.ListSandboxTriggers(ctx, pools.app, org, ""); err != nil || len(all) != 0 {
		t.Errorf("deleted: %v %v", all, err)
	}
}
