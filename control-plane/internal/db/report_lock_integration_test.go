package db_test

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Nodes report while people deploy and stop the same applications (#623).
func TestReportsAndChangesDoNotDeadlock(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.addWorkload("second")
	f.must(func() error {
		_, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, second, 80, db.AuditActor{})
		return err
	}())
	var secondReplica string
	f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM workload_replicas WHERE workload_id = $1::uuid`, second).Scan(&secondReplica))
	var wg sync.WaitGroup
	run := func(step func() error) {
		wg.Go(func() {
			for range 60 {
				if err := step(); err != nil && strings.Contains(err.Error(), "deadlock") {
					t.Error(err)
					return
				}
			}
		})
	}
	report := func(ids ...string) func() error {
		return func() error {
			items := make([]db.ObservedWorkload, len(ids))
			for i, id := range ids {
				items[i] = db.ObservedWorkload{ID: id, Status: "running", ContainerID: "c", ObservedGeneration: 1, Ready: true}
			}
			return db.ApplyObservedWorkloads(f.ctx, f.app, f.org, f.node, items)
		}
	}
	run(report(f.replica, secondReplica))
	run(report(secondReplica, f.replica))
	run(func() error {
		_, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, f.node)
		return err
	})
	var sequence atomic.Int64
	run(func() error {
		_, err := db.AdoptNodeInventory(f.ctx, f.app, f.org, f.node, db.NodeInventory{BootID: "boot", Sequence: sequence.Add(1), Replicas: []db.ObservedReplica{
			{ReplicaID: secondReplica, State: "running", ContainerID: "c"}, {ReplicaID: f.replica, State: "running", ContainerID: "c"}, {ReplicaID: "not-a-uuid"},
		}})
		return err
	})
	for _, id := range []string{f.workload, second} {
		run(func() error { return db.StopWorkload(f.ctx, f.app, f.org, id, db.AuditActor{}) })
		run(func() error {
			_, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, id, 80, db.AuditActor{})
			return err
		})
	}
	wg.Wait()
}
