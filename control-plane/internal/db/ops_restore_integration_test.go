package db_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// backup skips without the PostgreSQL programs, which the backups run.
func (f *adoptFixture) backup() db.Backup {
	f.t.Helper()
	for env, name := range map[string]string{"NORIX_PSQL": "psql", "NORIX_PG_DUMP": "pg_dump"} {
		if _, err := exec.LookPath(name); err != nil && os.Getenv(env) == "" {
			f.t.Skipf("%s is not installed", name)
		}
	}
	f.t.Setenv("NORIX_BACKUP_DIR", f.t.TempDir())
	f.t.Setenv("MIGRATION_DATABASE_URL", os.Getenv("NORIX_TEST_DATABASE_URL"))
	backup, err := db.CreatePostgresBackup(f.ctx, f.app, f.org, "owner@example.com")
	f.must(err)
	return backup
}

// keepConnections makes the restore close no connection, like one that the panel opens just after
// the restore closed the others: it stays idle and still knows the old tables.
func (f *adoptFixture) keepConnections() {
	f.t.Helper()
	psql := os.Getenv("NORIX_PSQL")
	if psql == "" {
		psql = "psql"
	}
	path, err := exec.LookPath(psql)
	f.must(err)
	script := "#!/bin/bash\nexec '" + path + "' \"${@//pg_terminate_backend(pid)/pid}\"\n"
	wrapper := filepath.Join(f.t.TempDir(), "psql")
	f.must(os.WriteFile(wrapper, []byte(script), 0o700))
	f.t.Setenv("NORIX_PSQL", wrapper)
}

// The panel works after a restore without a restart, and its nodes are not down (#592).
func TestRestoreNeedsNoRestart(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`UPDATE nodes SET last_seen_at = NOW() - interval '1 hour' WHERE id = $1::uuid`, f.node)
	backup := f.backup()
	f.keepConnections()
	f.desired()
	restored, err := db.RestorePostgresBackup(f.ctx, f.app, f.org, backup.ID)
	if err != nil {
		t.Fatalf("restore: %v (%s)", err, restored.Message)
	}
	f.admin.Reset()
	f.desired()
	marked, err := db.MarkStaleNodes(f.ctx, f.app, f.org)
	f.must(err)
	if len(marked) != 0 {
		t.Fatalf("the restore marked %d nodes offline", len(marked))
	}
}

// A restore brings back what was deleted and removes what came later. Only the organization that made
// the backup can use it (#349).
func TestRestoreReturnsToTheBackup(t *testing.T) {
	f := newAdoptFixture(t)
	count := func(name string) (n int) {
		t.Helper()
		f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM projects WHERE organization_id = $1::uuid AND name = $2`, f.org, name).Scan(&n))
		return n
	}
	f.exec(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'before the backup')`, f.org)
	backup := f.backup()
	f.exec(`DELETE FROM projects WHERE organization_id = $1::uuid AND name = 'before the backup'`, f.org)
	f.exec(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'after the backup')`, f.org)

	later, err := db.CreatePostgresBackup(f.ctx, f.app, f.org, "owner@example.com")
	f.must(err)
	if later.Filename == backup.Filename {
		t.Fatal("two backups share a file")
	}

	other := "00000000-0000-0000-0000-000000000349"
	if _, err := db.GetBackup(f.ctx, f.app, other, backup.ID); err == nil {
		t.Fatal("another organization can read the backup")
	}
	if _, err := db.RestorePostgresBackup(f.ctx, f.app, other, backup.ID); err == nil {
		t.Fatal("another organization restored the backup")
	}
	if count("after the backup") != 1 {
		t.Fatal("the refused restore changed the data")
	}

	restored, err := db.RestorePostgresBackup(f.ctx, f.app, f.org, backup.ID)
	if err != nil {
		t.Fatalf("restore: %v (%s)", err, restored.Message)
	}
	f.admin.Reset()
	if before, after := count("before the backup"), count("after the backup"); before != 1 || after != 0 {
		t.Fatalf("before = %d, after = %d", before, after)
	}
	// Both files are on the disk, so both stay in the list.
	for id, want := range map[string]string{backup.ID: "restored", later.ID: "completed"} {
		if got, err := db.GetBackup(f.ctx, f.app, f.org, id); err != nil || got.Status != want {
			t.Fatalf("backup after the restore = %+v, %v; want %s", got, err, want)
		}
	}
}

// A dump that fails half way leaves the panel as it was.
func TestFailedRestoreChangesNothing(t *testing.T) {
	f := newAdoptFixture(t)
	backup := f.backup()
	path := filepath.Join(os.Getenv("NORIX_BACKUP_DIR"), backup.Filename)
	dump, err := os.ReadFile(path)
	f.must(err)
	f.must(os.WriteFile(path, append(dump, []byte("\nSELECT broken;\n")...), 0o600))
	if _, err := db.RestorePostgresBackup(f.ctx, f.app, f.org, backup.ID); err == nil {
		t.Fatal("a broken dump has to fail")
	}
	f.admin.Reset()
	if got := f.desired(); got.ID == "" {
		t.Fatal("the failed restore removed the application")
	}
	if got, err := db.GetBackup(f.ctx, f.app, f.org, backup.ID); err != nil || got.Status != "completed" || got.Message == "" {
		t.Fatalf("the backup is not usable after the failed restore: %+v, %v", got, err)
	}
	// The failed restore shows as a task; reading a backup does not.
	tasks, err := db.ListTasks(f.ctx, f.app, f.org)
	f.must(err)
	if len(tasks) != 1 || tasks[0].Kind != "panel_restore" || !tasks[0].Fail {
		t.Fatalf("tasks = %+v", tasks)
	}
}

// pg_dump 17 and newer write a setting that PostgreSQL 16 rejects (#607).
func TestRestoreOfNewerPgDump(t *testing.T) {
	const setting = "SET transaction_timeout = 0;"
	f := newAdoptFixture(t)
	f.exec(`UPDATE projects SET name = E'first\n`+setting+`\nlast' WHERE organization_id = $1::uuid`, f.org)
	backup := f.backup()
	path := filepath.Join(os.Getenv("NORIX_BACKUP_DIR"), backup.Filename)
	dump, err := os.ReadFile(path)
	f.must(err)
	dump = bytes.Replace(dump, []byte("SET lock_timeout = 0;\n"), []byte("SET lock_timeout = 0;\n"+setting+"\n"), 1)
	f.must(os.WriteFile(path, dump, 0o600))
	if restored, err := db.RestorePostgresBackup(f.ctx, f.app, f.org, backup.ID); err != nil {
		t.Fatalf("restore: %v (%s)", err, restored.Message)
	}
	f.admin.Reset()
	f.desired()
	var name string
	f.must(f.admin.QueryRow(f.ctx, `SELECT name FROM projects WHERE organization_id = $1::uuid`, f.org).Scan(&name))
	if name != "first\n"+setting+"\nlast" {
		t.Fatalf("the restore changed the data: %q", name)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Fatalf("the restore left %d files, want 1", len(files))
	}
}
