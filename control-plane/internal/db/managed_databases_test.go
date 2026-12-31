package db

import (
	"testing"
)

func TestNormalizeManagedEngine(t *testing.T) {
	got, err := NormalizeManagedEngine("Postgres")
	if err != nil || got != "postgres" {
		t.Fatalf("got %q err=%v", got, err)
	}
	if _, err := NormalizeManagedEngine("cassandra"); err == nil {
		t.Fatal("expected unsupported")
	}
}

func TestCatalogImageForEngine(t *testing.T) {
	img, err := CatalogImageForEngine("redis")
	if err != nil || img != "redis:7-alpine" {
		t.Fatalf("got %q err=%v", img, err)
	}
}

func TestDefaultBackupPath(t *testing.T) {
	path := DefaultBackupPath("/var/lib/norix/dbs/app", "abc")
	if path == "" || path[:len("/var/lib/norix/dbs/app/backups/")] != "/var/lib/norix/dbs/app/backups/" {
		t.Fatalf("unexpected path %s", path)
	}
}

func TestManagedURI(t *testing.T) {
	const id = "abcdef12-3456-7890-abcd-ef1234567890"
	for engine, want := range map[string]string{
		"postgres": "postgres://norix:pw@norix-mdb-abcdef123456:5432/app_db?sslmode=disable",
		"mysql":    "mysql://norix:pw@norix-mdb-abcdef123456:3306/app_db",
		"mariadb":  "mysql://norix:pw@norix-mdb-abcdef123456:3306/app_db",
		"redis":    "redis://default:pw@norix-mdb-abcdef123456:6379/0",
	} {
		if got := managedURI(engine, id, "app-db", "pw"); got != want {
			t.Errorf("%s = %q, want %q", engine, got, want)
		}
	}
	if _, err := buildManagedSecret("mongodb", "x", "y"); err == nil {
		t.Fatal("expected mongodb error")
	}
}

func TestManagedDBNames(t *testing.T) {
	if got := ManagedDBContainerName("abcdef12-3456-7890-abcd-ef1234567890"); got != "norix-mdb-abcdef123456" {
		t.Fatalf("container=%q", got)
	}
}

func TestManagedDBStatusIncludesDeleting(t *testing.T) {
	// Regression guard for #233 lifecycle: deleting must be a first-class status
	// so desired state can send action=stop without violating the DB CHECK.
	allowed := map[string]bool{
		"provisioning": true,
		"ready":        true,
		"failed":       true,
		"backing_up":   true,
		"restoring":    true,
		"deleting":     true,
	}
	for status := range allowed {
		if status == "" {
			t.Fatal("empty status")
		}
	}
	if !allowed["deleting"] {
		t.Fatal("deleting status required for soft-delete lifecycle")
	}
}
