package db_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Automatic backups start once for each turn, the old ones go, and a failure is not silent (#522).
func TestScheduledBackups(t *testing.T) {
	migrationURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if migrationURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	t.Setenv("NORIX_BACKUP_S3_BUCKET", "")
	t.Setenv("AWS_S3_BUCKET", "")
	ctx := context.Background()
	if err := db.Migrate(migrationURL); err != nil {
		t.Fatal(err)
	}
	admin, err := db.Open(ctx, migrationURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	pool, err := db.Open(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	one := func(query string, args ...any) string {
		t.Helper()
		var value string
		must(admin.QueryRow(ctx, query, args...).Scan(&value))
		return value
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := admin.Exec(ctx, query, args...)
		must(err)
	}
	actor := db.AuditActor{Email: "a@b.c"}
	org := one(`INSERT INTO organizations (name, slug) VALUES ('sched', 'sched-' || md5(random()::text)) RETURNING id::text`)
	defer admin.Exec(ctx, `DELETE FROM organizations WHERE id = $1::uuid`, org)
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'p') RETURNING id::text`, org)
	node := one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket) VALUES ($1::uuid, 'n1', '\x01', 'online', TRUE) RETURNING id::text`, org)
	_, err = db.UpsertNotificationChannel(ctx, pool, org, db.NotificationChannelInput{
		ProjectID: project, Name: "ops", Kind: "email", Target: "ops@example.com", Events: []string{"backup.failed"}, Enabled: true,
	}, actor)
	must(err)

	if _, err := admin.Exec(ctx, `INSERT INTO environments (organization_id, project_id, name, slug) VALUES ($1::uuid, $2::uuid, 'Production', 'production')`, org, project); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateManagedDatabase(ctx, pool, org, project, "", "postgres", "bad", "every day", 0); !errors.Is(err, db.ErrManagedOperation) {
		t.Fatalf("a schedule that is not valid: %v", err)
	}
	created, err := db.CreateManagedDatabase(ctx, pool, org, project, "", "postgres", "shop", " 0  3 * * * ", 0)
	must(err)
	if created.BackupSchedule != "0 3 * * *" || created.NextBackupAt == nil || created.BackupKeep != 7 {
		t.Fatalf("created = %+v", created)
	}
	// Once a year: with "every minute", a new turn could start in the middle of the test.
	_, err = db.SetManagedBackupPlan(ctx, pool, org, created.ID, "0 0 1 1 *", 2, actor)
	must(err)

	plan := func() db.DesiredManagedDatabase {
		t.Helper()
		items, err := db.ListDesiredManagedDatabasesForNode(ctx, pool, org, node)
		if err != nil || len(items) != 1 {
			t.Fatalf("plan = %v, %v", items, err)
		}
		return items[0]
	}
	report := func(observed db.ObservedManagedDatabase) {
		t.Helper()
		observed.ID, observed.Status = created.ID, "ready"
		must(db.ApplyObservedManagedDatabases(ctx, pool, org, node, []db.ObservedManagedDatabase{observed}))
	}
	backups := func() (out []db.ManagedOperation) {
		t.Helper()
		out, err := db.ListManagedOperations(ctx, pool, org, created.ID)
		must(err)
		return out
	}
	count := func(status string) (n int) {
		for _, op := range backups() {
			if op.Status == status {
				n++
			}
		}
		return n
	}
	due := func() {
		t.Helper()
		exec(`UPDATE managed_databases SET backup_next_at = NOW() - INTERVAL '3 hours' WHERE id = $1::uuid`, created.ID)
	}
	tick := func() { t.Helper(); must(db.StartScheduledBackups(ctx, pool, org)) }
	finish := func(status, reason string) {
		t.Helper()
		op := plan()
		if op.Operation != "backup" {
			t.Fatalf("no backup in the plan: %+v", op)
		}
		report(db.ObservedManagedDatabase{OperationID: op.OperationID, OperationStatus: status, OperationError: reason, OperationSize: 10})
	}

	// Before the database starts for the first time, the turn waits.
	due()
	tick()
	if len(backups()) != 0 {
		t.Fatal("a backup of a database that has not started")
	}
	plan()
	report(db.ObservedManagedDatabase{})

	// Two control planes at the same time: one backup.
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			if err := db.StartScheduledBackups(ctx, pool, org); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if ops := backups(); len(ops) != 1 || !ops[0].Scheduled {
		t.Fatalf("backups = %+v", ops)
	}
	finish("done", "")
	tick()
	if len(backups()) != 1 {
		t.Fatal("the same turn ran twice")
	}

	// The one of a person does not count and does not go.
	_, err = db.StartManagedOperation(ctx, pool, org, created.ID, "backup", "", actor)
	must(err)
	manual := backups()[0].ID
	due()
	tick()
	if len(backups()) != 2 {
		t.Fatal("a scheduled backup started during another one")
	}
	finish("done", "")
	for range 3 {
		due()
		tick()
		finish("done", "")
	}
	if done, deleting := count("done"), count("deleting"); done != 3 || deleting != 2 {
		t.Fatalf("done = %d, deleting = %d", done, deleting)
	}
	old := plan().DeleteBackupFiles
	if len(old) != 2 {
		t.Fatalf("files to delete = %v", old)
	}
	// Only a file that the node confirms is forgotten.
	report(db.ObservedManagedDatabase{DeletedBackupFiles: old[:1]})
	if left := plan().DeleteBackupFiles; !slices.Equal(left, old[1:]) {
		t.Fatalf("left = %v, want %v", left, old[1:])
	}
	report(db.ObservedManagedDatabase{DeletedBackupFiles: []string{old[1], backups()[0].File}})
	if done, deleting := count("done"), count("deleting"); done != 3 || deleting != 0 {
		t.Fatalf("a good backup was forgotten: done = %d, deleting = %d", done, deleting)
	}

	// Failures delete nothing, and each one leaves an alert and a notification.
	for range 3 {
		due()
		tick()
		finish("failed", "no space")
	}
	exec(`UPDATE nodes SET status = 'offline' WHERE id = $1::uuid`, node)
	due()
	tick()
	if ops := backups(); ops[0].Status != "failed" || !strings.Contains(ops[0].Error, "n1 is offline") {
		t.Fatalf("offline: %+v", ops[0])
	}
	exec(`UPDATE nodes SET status = 'online' WHERE id = $1::uuid`, node)
	if done := count("done"); done != 3 {
		t.Fatalf("done = %d after the failures", done)
	}
	if n := one(`SELECT count(*)::text FROM notification_outbox WHERE organization_id = $1::uuid AND event_kind = 'backup.failed'`, org); n != "4" {
		t.Fatalf("notifications = %s", n)
	}
	if n := one(`SELECT count(*)::text FROM ops_alert_events WHERE organization_id = $1::uuid AND kind = 'backup.failed'`, org); n != "4" {
		t.Fatalf("alerts = %s", n)
	}

	// A person can delete one backup, and not while a restore may be reading it.
	_, err = db.StartManagedOperation(ctx, pool, org, created.ID, "restore", manual, actor)
	must(err)
	if err := db.DeleteManagedBackup(ctx, pool, org, created.ID, manual, actor); !errors.Is(err, db.ErrManagedOperation) {
		t.Fatalf("deleted during a restore: %v", err)
	}
	restore := plan()
	report(db.ObservedManagedDatabase{OperationID: restore.OperationID, OperationStatus: "done"})
	must(db.DeleteManagedBackup(ctx, pool, org, created.ID, manual, actor))
	if err := db.DeleteManagedBackup(ctx, pool, org, created.ID, manual, actor); !errors.Is(err, db.ErrManagedOperation) {
		t.Fatalf("deleted twice: %v", err)
	}
	report(db.ObservedManagedDatabase{DeletedBackupFiles: plan().DeleteBackupFiles})
	if ops := backups(); ops[0].Kind != "restore" || ops[0].BackupID != "" {
		t.Fatalf("the history of the restore is lost: %+v", ops[0])
	}

	// Without a schedule nothing starts and nothing is deleted.
	stopped, err := db.SetManagedBackupPlan(ctx, pool, org, created.ID, "", 0, actor)
	must(err)
	if stopped.NextBackupAt != nil || stopped.BackupKeep != 2 {
		t.Fatalf("stopped = %+v", stopped)
	}
	before := len(backups())
	tick()
	// Two automatic backups and the restore.
	if len(backups()) != before || count("done") != 3 {
		t.Fatal("something changed without a schedule")
	}

	// In S3 the control plane deletes, and tries again when S3 refuses.
	answer, paths := http.StatusForbidden, []string{}
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		w.WriteHeader(answer)
	}))
	defer s3.Close()
	t.Setenv("NORIX_BACKUP_S3_BUCKET", "bucket")
	t.Setenv("NORIX_BACKUP_S3_ENDPOINT", s3.URL)
	t.Setenv("NORIX_BACKUP_S3_ACCESS_KEY_ID", "key")
	t.Setenv("NORIX_BACKUP_S3_SECRET_ACCESS_KEY", "secret")
	_, err = db.StartManagedOperation(ctx, pool, org, created.ID, "backup", "", actor)
	must(err)
	finish("done", "")
	remote := backups()[0]
	must(db.DeleteManagedBackup(ctx, pool, org, created.ID, remote.ID, actor))
	report(db.ObservedManagedDatabase{DeletedBackupFiles: []string{remote.File}})
	if err := db.DeleteRemoteBackups(ctx, pool, org); err == nil || strings.Contains(err.Error(), "Signature") {
		t.Fatalf("S3 refused: %v", err)
	}
	if op := backups()[0]; op.ID != remote.ID || op.Error == "" {
		t.Fatalf("the reason is lost: %+v", op)
	}
	answer = http.StatusNoContent
	must(db.DeleteRemoteBackups(ctx, pool, org))
	must(db.DeleteRemoteBackups(ctx, pool, org))
	if op := backups()[0]; op.ID == remote.ID {
		t.Fatalf("still there: %+v", op)
	}
	if want := "DELETE /bucket/norix/managed/" + created.ID + "/" + remote.File; len(paths) != 2 || paths[1] != want {
		t.Fatalf("requests = %v, want %s", paths, want)
	}
}
