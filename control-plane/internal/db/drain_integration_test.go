package db_test

import (
	"errors"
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
