package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Creating an application dropped its probes (#589).
func TestNewApplicationKeepsItsProbes(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	for name, want := range map[string]string{"tcp": "tcp", "default": ""} {
		created, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
			ProjectID: project, Name: name, ImageOrSource: "postgres:16-alpine", Runtime: "container",
			MemoryLimitMB: 64, ContainerPort: 5432, ReplicaCount: 1,
			ProbeSpec: db.ProbeSpec{Readiness: db.ProbeConfig{Type: want}},
		}, db.AuditActor{})
		f.must(err)
		var got string
		f.must(f.admin.QueryRow(f.ctx, `SELECT COALESCE(probe_spec->'readiness'->>'type', '') FROM workloads WHERE id = $1::uuid`, created.ID).Scan(&got))
		if got != want {
			t.Errorf("%s: saved %q, want %q", name, got, want)
		}
	}
}
