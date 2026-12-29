package db_test

import (
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// #679: each node asks for its network at each check-in. With 32 nodes, writing it again made them wait for each other.
func TestTheNetworkIsOnlyWrittenWhenItChanges(t *testing.T) {
	f := newAdoptFixture(t)
	f.addWorkload("api")
	// Another project whose name gives the same DNS names.
	second, err := db.CreateProject(f.ctx, f.app, f.org, "Adopt!", db.AuditActor{})
	f.must(err)
	_, err = db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: second.ID, Name: "web", ImageOrSource: "nginx:1", Runtime: "container",
		MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1}, db.AuditActor{})
	f.must(err)
	written := func() (rows string) {
		t.Helper()
		_, err := db.GetDesiredNetworkPlan(f.ctx, f.app, f.org, f.node)
		f.must(err)
		f.must(f.admin.QueryRow(f.ctx, `SELECT string_agg(row, ' ' ORDER BY row) FROM (
			SELECT name || '=' || value || '@' || xmin::text AS row FROM network_dns_records WHERE organization_id = $1::uuid
			UNION ALL SELECT project_id || '=' || isolation_mark || '@' || xmin::text FROM project_network WHERE organization_id = $1::uuid) r`, f.org).Scan(&rows))
		return rows
	}
	first := written()
	if again := written(); again != first {
		t.Errorf("written again without a change:\n%s\n%s", first, again)
	}
	f.exec(`UPDATE nodes SET wg_address = '10.90.0.77/32' WHERE id = $1::uuid`, f.node)
	if moved := written(); !strings.Contains(moved, "web.adopt.norix.internal=10.90.0.77@") {
		t.Errorf("a new address of the node did not arrive: %s", moved)
	}
}
