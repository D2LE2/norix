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
