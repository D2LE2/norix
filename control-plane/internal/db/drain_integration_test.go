package db_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) drain(node string) {
	f.t.Helper()
	_, err := db.SetNodeDrain(f.ctx, f.app, f.org, node, true, db.AuditActor{})
	f.must(err)
	_, err = db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
}

// The old copy answers until the new one works, and the node cannot be removed meanwhile (#578).
func TestDrainStartsTheNewCopyBeforeItStopsTheOldOne(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.addNode("node-2")
	f.drain(f.node)
	if f.assigned() != second {
		t.Fatal("the replica stayed on the draining node")
	}
	if items := f.plan(second); len(items) != 1 || items[0].Action != "run" {
		t.Fatalf("plan of the new node: %+v", items)
	}
	for _, status := range []string{"deploying", "failed", "unready"} {
		f.reportFrom(second, f.replica, status, "", f.row().Generation)
		if items := f.plan(f.node); len(items) != 0 {
			t.Fatalf("new copy %s: the old one is stopped: %+v", status, items)
		}
	}
	if err := db.DeleteNode(f.ctx, f.app, f.org, f.node, db.AuditActor{}); !errors.Is(err, db.ErrNodeHasActiveWorkloads) {
		t.Fatalf("a node with a copy that still answers was removed: %v", err)
	}

	f.reportFrom(second, f.replica, "running", "c2", f.row().Generation)
	order := f.mustRemove(f.node, f.replica)
	f.reportFrom(f.node, f.replica, "stopped", "", order.DesiredGeneration)
	f.must(db.DeleteNode(f.ctx, f.app, f.org, f.node, db.AuditActor{}))
}

// Without another node the application stays where it is, running.
func TestDrainWithoutAnotherNodeStopsNothing(t *testing.T) {
	f := newAdoptFixture(t)
	f.drain(f.node)
	if got := f.row(); f.assigned() != f.node || got.Status != "running" || got.Action != "none" {
		t.Fatalf("the application changed: %+v", got)
	}
}

// Its data is on that node: the application keeps running there.
func TestDrainKeepsAnApplicationWithAVolumeRunning(t *testing.T) {
	f := newAdoptFixture(t)
	f.addNode("node-2")
	_, err := f.admin.Exec(f.ctx, `UPDATE workloads SET volume_mounts = '[{"name":"data","mount_path":"/data"}]' WHERE id = $1::uuid`, f.workload)
	f.must(err)
	f.drain(f.node)
	if got := f.row(); f.assigned() != f.node || got.Status != "running" || got.Action != "none" {
		t.Fatalf("the application changed: %+v", got)
	}
}

// The database would stay without a node, and its data on a server that Norix no longer knows (#345).
func TestNodeWithADatabaseCannotBeRemoved(t *testing.T) {
	f := newAdoptFixture(t)
	node := f.addNode("node-2")
	var database string
	f.must(f.admin.QueryRow(f.ctx, `
		INSERT INTO managed_databases (organization_id, project_id, environment_id, engine, name, status, node_id, container_id)
		SELECT organization_id, project_id, environment_id, 'postgres', 'orders', 'ready', $2::uuid, 'c9' FROM workloads WHERE id = $1::uuid
		RETURNING id::text`, f.workload, node).Scan(&database))
	remove := func() error { return db.DeleteNode(f.ctx, f.app, f.org, node, db.AuditActor{}) }
	blocked := func(when string) {
		t.Helper()
		if err := remove(); !errors.Is(err, db.ErrNodeHasActiveWorkloads) || !strings.Contains(err.Error(), "orders") {
			t.Fatalf("%s: %v, want an error that names the database", when, err)
		}
	}
	blocked("ready")
	if names, err := db.ListStatefulNamesOnNode(f.ctx, f.app, f.org, node); err != nil || len(names) != 1 || names[0] != "orders" {
		t.Fatalf("the drain does not mention the database: %v, %v", names, err)
	}

	_, err := db.DeleteManagedDatabase(f.ctx, f.app, f.org, database)
	f.must(err)
	blocked("the node can still confirm the delete")
	_, err = f.admin.Exec(f.ctx, `UPDATE nodes SET status = 'offline' WHERE id = $1::uuid`, node)
	f.must(err)
	f.must(remove())
	var left int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM managed_databases WHERE id = $1::uuid`, database).Scan(&left))
	if left != 0 {
		t.Fatal("the database waits forever for a node that does not exist")
	}
}
