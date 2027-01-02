package db_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) addWorkload(name string) string {
	f.t.Helper()
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	workload, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
		ProjectID: project, Name: name, ImageOrSource: "nginx:1", Runtime: "container",
		MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1,
	}, db.AuditActor{})
	f.must(err)
	return workload.ID
}

// ports fails if a port has two owners, and returns how many are in use.
func (f *adoptFixture) ports() (used int) {
	f.t.Helper()
	rows, err := f.admin.Query(f.ctx, `
		SELECT port, count(*) FROM (
			SELECT host_port AS port FROM workload_replicas WHERE organization_id = $1::uuid
			UNION ALL SELECT surge_host_port FROM workload_replicas WHERE organization_id = $1::uuid
			UNION ALL SELECT host_port FROM managed_databases WHERE organization_id = $1::uuid
		) p WHERE port > 0 GROUP BY port`, f.org)
	f.must(err)
	defer rows.Close()
	for rows.Next() {
		var port, owners int
		f.must(rows.Scan(&port, &owners))
		if owners > 1 {
			f.t.Errorf("port %d has %d owners", port, owners)
		}
		used++
	}
	f.must(rows.Err())
	return used
}

// Apps, their temporary ports and databases ask for a port at the same time (#523).
func TestHostPortsAreNotShared(t *testing.T) {
	f := newAdoptFixture(t)
	t.Setenv("NORIX_BUILD_SECRETS_KEY", "abababababababababababababababababababababababababababababababab")
	const apps = 8
	ids := make([]string, apps)
	for i := range ids {
		ids[i] = f.addWorkload(fmt.Sprintf("app-%d", i))
	}
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	for i := range 3 {
		_, err := db.CreateManagedDatabase(f.ctx, f.app, f.org, project, "", "postgres", fmt.Sprintf("db%d", i), "", 0)
		f.must(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for _, id := range ids {
		wg.Go(func() {
			_, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, id, 80, db.AuditActor{})
			errs <- err
		})
	}
	// The heartbeat and the long poll of the agent ask for the same plan.
	for range 4 {
		wg.Go(func() {
			for range 5 {
				_, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, f.node)
				errs <- err
			}
		})
		wg.Go(func() {
			_, err := db.ListDesiredManagedDatabasesForNode(f.ctx, f.app, f.org, f.node)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if used := f.ports(); used < 1+apps+3 {
		t.Errorf("%d ports in use, want at least %d", used, 1+apps+3)
	}
}

// Every reader of the plan must see the temporary port that is saved: another one looks free.
func TestSurgePortIsTheSavedOne(t *testing.T) {
	f := newAdoptFixture(t)
	f.deploy()
	var wg sync.WaitGroup
	got := make([]int32, 6)
	for i := range got {
		wg.Go(func() {
			items, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, f.node)
			if err == nil && len(items) == 1 {
				got[i] = items[0].SurgeHostPort
			}
		})
	}
	wg.Wait()
	var saved int32
	f.must(f.admin.QueryRow(f.ctx, `SELECT COALESCE(surge_host_port, 0) FROM workload_replicas WHERE id = $1::uuid`, f.replica).Scan(&saved))
	for _, port := range got {
		if port != saved || port == 0 {
			t.Fatalf("plans = %v, saved %d", got, saved)
		}
	}
}

// Installations that already have two apps on one port recover with a deploy.
func TestDeployLeavesASharedPort(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.addWorkload("second")
	_, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, second, 80, db.AuditActor{})
	f.must(err)
	_, err = f.admin.Exec(f.ctx, `
		UPDATE workload_replicas SET host_port = (SELECT host_port FROM workload_replicas WHERE id = $1::uuid)
		WHERE workload_id = $2::uuid`, f.replica, second)
	f.must(err)

	port := func(workload string) (port int32) {
		f.must(f.admin.QueryRow(f.ctx, `SELECT host_port FROM workload_replicas WHERE workload_id = $1::uuid`, workload).Scan(&port))
		return port
	}
	first := port(f.workload)
	deployment, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, second, 80, db.AuditActor{})
	f.must(err)
	if port(second) == first || deployment.HostPort != port(second) {
		t.Fatalf("second app on %d (deployment %d), first on %d", port(second), deployment.HostPort, first)
	}
	// Without a conflict the port stays: people have it in their firewall.
	f.deploy()
	if port(f.workload) != first {
		t.Fatalf("first app moved from %d to %d", first, port(f.workload))
	}
}

// The public services of a Compose stack get their ports before the first deploy, and keep them.
func TestClaimHostPort(t *testing.T) {
	f := newAdoptFixture(t)
	claim := func(workload string, preferred int32) int32 {
		t.Helper()
		port, err := db.ClaimHostPort(f.ctx, f.app, f.org, workload, preferred)
		f.must(err)
		return port
	}
	api, web, admin := f.addWorkload("api"), f.addWorkload("front"), f.addWorkload("admin")
	first, second := claim(api, 0), claim(web, 0)
	if first == second {
		t.Fatalf("two services on port %d", first)
	}
	if got := claim(admin, 25000); got != 25000 {
		t.Fatalf("free port 25000 became %d", got)
	}
	// 3000 is what a Compose file publishes. Norix never uses it, so the address must not say it.
	if got := claim(f.addWorkload("app"), 3000); db.HostPortNeedsRealloc(got) {
		t.Fatalf("claimed %d, outside the range", got)
	}
	if got := claim(f.addWorkload("other"), 25000); got == 25000 {
		t.Fatal("port 25000 given twice")
	}
	deployment, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, web, 80, db.AuditActor{})
	f.must(err)
	if deployment.HostPort != second {
		t.Fatalf("deployed on %d, claimed %d", deployment.HostPort, second)
	}
	f.ports()
}
