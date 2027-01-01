package db_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A service of the catalog does not start before its database answers, and it does not wait forever (#798).
func TestServiceWaitsForItsDatabase(t *testing.T) {
	f := newAdoptFixture(t)
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	blog, workload := f.addWorkload("blog"), db.Workload{Name: "blog"}
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, blog).Scan(&workload.ProjectID))
	database, _, err := db.CreateDatabaseForApp(f.ctx, f.app, f.org, &workload, "postgres", db.AuditActor{})
	f.must(err)
	status := func(status string) {
		t.Helper()
		f.must(db.ApplyObservedManagedDatabases(f.ctx, f.app, f.org, f.node, []db.ObservedManagedDatabase{{ID: database, Status: status}}))
	}
	starts := func(want bool, when string) {
		t.Helper()
		got := slices.ContainsFunc(f.plan(f.node), func(item db.DesiredWorkload) bool { return item.Name == "blog" })
		if got != want {
			t.Fatalf("%s: starts = %v, want %v", when, got, want)
		}
	}

	_, _, err = db.DeployWorkloadReplicas(f.ctx, f.app, f.org, blog, 80, db.AuditActor{})
	f.must(err)
	status("provisioning")
	starts(false, "its database starts")
	status("ready")
	starts(true, "its database answers")
	status("failed")
	starts(true, "its database failed: the app says it")

	status("provisioning")
	_, err = f.admin.Exec(f.ctx, `UPDATE managed_databases SET created_at = NOW() - INTERVAL '11 minutes' WHERE id = $1::uuid`, database)
	f.must(err)
	starts(true, "it waited ten minutes")

	_, err = f.admin.Exec(f.ctx, `UPDATE managed_databases SET created_at = NOW() WHERE id = $1::uuid`, database)
	f.must(err)
	var replica string
	f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM workload_replicas WHERE workload_id = $1::uuid`, blog).Scan(&replica))
	f.reportFrom(f.node, replica, "running", "container", 1)
	starts(true, "the app already started once")
}
