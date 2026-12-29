package db_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// #679: the containers of several apps with a domain start at the same moment, each one on its node. No report
// may get lost, and an app without a domain does not make the proxies read their routes again.
func TestReportsAtTheSameTimeAllArrive(t *testing.T) {
	f := newAdoptFixture(t)
	generations := func() (n int) {
		f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM edge_snapshots WHERE organization_id = $1::uuid`, f.org).Scan(&n))
		return n
	}
	before := generations()
	f.report("running", "without-domain", f.row().Generation)
	if generations() != before {
		t.Error("an app without a domain changed the proxies")
	}
	const apps = 12
	replicas := make([]string, apps)
	for i := range replicas {
		app := f.addWorkload(fmt.Sprintf("app-%d", i))
		_, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, app, 80, db.AuditActor{})
		f.must(err)
		f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM workload_replicas WHERE workload_id = $1::uuid`, app).Scan(&replicas[i]))
		f.exec(`INSERT INTO domain_routes (organization_id, workload_id, hostname, status) VALUES ($1::uuid, $2::uuid, $3, 'active')`, f.org, app, app+".example.com")
	}
	before = generations()
	start := make(chan struct{})
	var all sync.WaitGroup
	for _, replica := range replicas {
		all.Go(func() {
			<-start
			if err := db.ApplyObservedWorkloads(f.ctx, f.app, f.org, f.node, []db.ObservedWorkload{{
				ID: replica, Status: "running", ContainerID: "c-" + replica, ObservedGeneration: 1, HostPort: 20000, Ready: true}}); err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	all.Wait()
	var running int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM workload_replicas WHERE id = ANY($1::uuid[]) AND status = 'running'`, replicas).Scan(&running))
	if running != apps || generations() != before+apps {
		t.Errorf("%d of %d reports arrived, and the proxies have %d changes", running, apps, generations()-before)
	}
}
