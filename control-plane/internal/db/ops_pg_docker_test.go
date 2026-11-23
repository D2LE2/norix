package db

import (
	"testing"
)

func TestPostgresDockerContainerHonorsEnv(t *testing.T) {
	t.Setenv("NORIX_PG_DOCKER", "custom-pg")
	if got := postgresDockerContainer(); got != "custom-pg" {
		t.Fatalf("got %q, want custom-pg", got)
	}
}

func TestPostgresDockerContainerDefaultName(t *testing.T) {
	t.Setenv("NORIX_PG_DOCKER", "")
	got := postgresDockerContainer()
	switch got {
	case "norix-postgres", "norix-postgres-1":
		// Prefer a running compose container when present; else deploy/postgresql name.
	default:
		t.Fatalf("got %q, want norix-postgres or norix-postgres-1", got)
	}
}
