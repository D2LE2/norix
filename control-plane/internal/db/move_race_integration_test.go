package db_test

import (
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The task that places applications without a server reads its list first. A deploy that ends before
// the task writes must win: its port was already given to the user.
func TestAMoveDoesNotUndoADeploy(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	app, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
		ProjectID: project, Name: "new", ImageOrSource: "nginx:1", Runtime: "container",
		MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1,
	}, db.AuditActor{})
	f.must(err)

	// Holding the lock of the ports stops the task between reading and writing.
	deploy, err := f.admin.Begin(f.ctx)
	f.must(err)
	defer deploy.Rollback(f.ctx)
	var pid int
	f.must(deploy.QueryRow(f.ctx, `SELECT pg_backend_pid() FROM (SELECT pg_advisory_xact_lock(hashtextextended('norix.host_ports:' || $1::text, 0))) l`, f.org).Scan(&pid))
	type result struct {
		moved int64
		err   error
	}
	done := make(chan result, 1)
	go func() {
		moved, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
		done <- result{moved, err}
	}()
	for waiting, end := false, time.Now().Add(20*time.Second); !waiting; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the task never waited for the lock")
		}
		f.must(f.admin.QueryRow(f.ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting))
	}
	_, err = deploy.Exec(f.ctx, `UPDATE workload_replicas SET assigned_node_id = $2::uuid, host_port = 25555,
		desired_generation = desired_generation + 1, desired_action = 'run', status = 'deploying' WHERE workload_id = $1::uuid`, app.ID, f.node)
	f.must(err)
	f.must(deploy.Commit(f.ctx))

	got := <-done
	f.must(got.err)
	var port int
	f.must(f.admin.QueryRow(f.ctx, `SELECT host_port FROM workload_replicas WHERE workload_id = $1::uuid`, app.ID).Scan(&port))
	if got.moved != 0 || port != 25555 {
		t.Fatalf("the task changed the deploy: moved %d, port %d", got.moved, port)
	}
}
