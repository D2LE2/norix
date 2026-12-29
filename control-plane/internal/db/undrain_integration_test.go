package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The end of a drain makes the node available again (#580).
func TestStopDrainMakesTheNodeAvailable(t *testing.T) {
	f := newAdoptFixture(t)
	request := db.ScheduleRequestFromWorkload(db.Workload{Runtime: "container", MemoryLimitMB: 64})
	set := func(draining bool) db.Node {
		t.Helper()
		node, err := db.SetNodeDrain(f.ctx, f.app, f.org, f.node, draining, db.AuditActor{})
		f.must(err)
		return node
	}
	if node := set(true); !node.Draining || !node.Cordoned {
		t.Fatalf("draining: %+v", node)
	}
	if _, err := db.PickScheduledNode(f.ctx, f.app, f.org, request); err == nil {
		t.Fatal("a draining node was chosen")
	}
	if node := set(false); node.Draining || node.Cordoned {
		t.Fatalf("after the drain: %+v", node)
	}
	node, err := db.PickScheduledNode(f.ctx, f.app, f.org, request)
	f.must(err)
	if node.ID != f.node {
		t.Fatalf("chosen %s, want %s", node.ID, f.node)
	}
}
