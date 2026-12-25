package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A new application starts without a click on "Deploy": that version must be in the history too,
// or there is nothing to roll back to after the first change.
func TestTheFirstVersionIsInTheHistory(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	app, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
		ProjectID: project, Name: "new", ImageOrSource: "nginx:1", Runtime: "container", Environment: map[string]string{"A": "1"},
		MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 2,
	}, db.AuditActor{})
	f.must(err)

	history := func() []db.WorkloadRelease {
		t.Helper()
		_, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
		f.must(err)
		releases, err := db.ListWorkloadReleases(f.ctx, f.app, f.org, app.ID, 10)
		f.must(err)
		return releases
	}
	releases := history()
	if len(releases) != 1 || releases[0].ImageOrSource != "nginx:1" || releases[0].Generation == 0 {
		t.Fatalf("releases after the first start: %+v", releases)
	}
	first, err := db.GetWorkloadRelease(f.ctx, f.app, f.org, releases[0].ID)
	f.must(err)
	if first.Environment["A"] != "1" {
		t.Errorf("variables: %v", first.Environment)
	}

	// A move to another server is the same version, not a new one.
	f.addNode("node-2")
	f.exec(`UPDATE nodes SET status = 'offline' WHERE id = (SELECT assigned_node_id FROM workload_replicas WHERE workload_id = $1::uuid AND replica_index = 0)`, app.ID)
	if releases = history(); len(releases) != 1 {
		t.Errorf("releases after a move: %d", len(releases))
	}
}
