package db_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A backup or a restore is done only when the agent of that node says so (#511).
func TestManagedDatabaseOperations(t *testing.T) {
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

	one := func(query string, args ...any) string {
		t.Helper()
		var id string
		if err := admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	org := one(`INSERT INTO organizations (name, slug) VALUES ('managed-ops', 'managed-ops-' || md5(random()::text)) RETURNING id::text`)
	defer admin.Exec(ctx, `DELETE FROM organizations WHERE id = $1::uuid`, org)
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'p') RETURNING id::text`, org)
	node := one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket) VALUES ($1::uuid, 'n1', '\x01', 'online', TRUE) RETURNING id::text`, org)
	other := one(`INSERT INTO nodes (organization_id, name, token_hash, status) VALUES ($1::uuid, 'n2', '\x02', 'online') RETURNING id::text`, org)

	if _, err := admin.Exec(ctx, `INSERT INTO environments (organization_id, project_id, name, slug) VALUES ($1::uuid, $2::uuid, 'Production', 'production')`, org, project); err != nil {
		t.Fatal(err)
	}
	created, err := db.CreateManagedDatabase(ctx, pool, org, project, "", "postgres", "shop", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	report := func(nodeID string, observed db.ObservedManagedDatabase) db.ManagedDatabase {
		t.Helper()
		observed.ID, observed.Status = created.ID, "ready"
		if err := db.ApplyObservedManagedDatabases(ctx, pool, org, nodeID, []db.ObservedManagedDatabase{observed}); err != nil {
			t.Fatal(err)
		}
		item, err := db.GetManagedDatabase(ctx, pool, org, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	plan := func() db.DesiredManagedDatabase {
		t.Helper()
		items, err := db.ListDesiredManagedDatabasesForNode(ctx, pool, org, node)
		if err != nil || len(items) != 1 {
			t.Fatalf("plan = %v, %v", items, err)
		}
		return items[0]
	}
	start := func(kind string) error {
		_, err := db.StartManagedOperation(ctx, pool, org, created.ID, kind, "", db.AuditActor{Email: "a@b.c"})
		return err
	}

	if err := start("backup"); !errors.Is(err, db.ErrManagedOperation) {
		t.Fatalf("a database without a node accepted a backup: %v", err)
	}
	plan()
	item := report(node, db.ObservedManagedDatabase{})
	if want := "@" + db.ManagedDBContainerName(created.ID) + ":5432/shop"; !strings.Contains(item.ConnectionURI, want) {
		t.Fatalf("uri = %q, want %q", item.ConnectionURI, want)
	}
	uri, err := db.RevealManagedDatabaseURI(ctx, pool, org, created.ID, db.AuditActor{Email: "a@b.c"})
	if err != nil || strings.Contains(uri, "***") || strings.Replace(uri, plan().EnvVars["POSTGRES_PASSWORD"], "******", 1) != item.ConnectionURI {
		t.Fatalf("revealed %q, %v", uri, err)
	}
	if n := one(`SELECT count(*)::text FROM audit_events WHERE organization_id = $1::uuid AND action = 'database.uri_revealed'`, org); n != "1" {
		t.Fatalf("audit events = %s", n)
	}

	if err := start("restore"); !errors.Is(err, db.ErrManagedOperation) {
		t.Fatalf("restore without backups: %v", err)
	}
	if err := start("backup"); err != nil {
		t.Fatal(err)
	}
	if err := start("backup"); !errors.Is(err, db.ErrManagedOperation) {
		t.Fatalf("two backups at the same time: %v", err)
	}
	backup := plan()
	if backup.Operation != "backup" || backup.OperationID == "" || backup.BackupFile == "" {
		t.Fatalf("plan = %+v", backup)
	}
	// "ready" is the container; the backup continues.
	if item = report(node, db.ObservedManagedDatabase{}); item.Status != "backing_up" || item.LastBackupAt != nil {
		t.Fatalf("status = %s", item.Status)
	}
	done := db.ObservedManagedDatabase{OperationID: backup.OperationID, OperationStatus: "done", OperationSize: 42}
	if item = report(other, done); item.Status != "backing_up" {
		t.Fatal("another node finished the backup")
	}
	if item = report(node, done); item.Status != "ready" || item.LastBackupAt == nil {
		t.Fatalf("after the backup: %+v", item)
	}
	if again := plan(); again.OperationID != "" {
		t.Fatal("the agent would run the backup again")
	}

	// A failed restore keeps the reason and does not break the database.
	if err := start("restore"); err != nil {
		t.Fatal(err)
	}
	restore := plan()
	if restore.Operation != "restore" || restore.BackupFile != backup.BackupFile {
		t.Fatalf("plan = %+v", restore)
	}
	item = report(node, db.ObservedManagedDatabase{OperationID: restore.OperationID, OperationStatus: "failed", OperationError: "no space"})
	operations, err := db.ListManagedOperations(ctx, pool, org, created.ID)
	if err != nil || item.Status != "ready" || len(operations) != 2 || operations[0].Error != "no space" || operations[1].SizeBytes != 42 {
		t.Fatalf("status = %s, operations = %+v, %v", item.Status, operations, err)
	}

	// An agent without support never answers.
	if err := start("backup"); err != nil {
		t.Fatal(err)
	}
	plan()
	if _, err := admin.Exec(ctx, `UPDATE managed_database_operations SET sent_at = NOW() - INTERVAL '5 minutes' WHERE status = 'pending'`); err != nil {
		t.Fatal(err)
	}
	if item = report(node, db.ObservedManagedDatabase{}); item.Status != "ready" {
		t.Fatalf("still waiting for an old agent: %s", item.Status)
	}
}
