package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) plan(node string) []db.DesiredWorkload {
	f.t.Helper()
	items, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, node)
	f.must(err)
	return items
}

func (f *adoptFixture) reportFrom(node, replica, status, container string, generation int64) {
	f.t.Helper()
	f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, node, []db.ObservedWorkload{{
		ID: replica, Status: status, ContainerID: container, ObservedGeneration: generation, Ready: true,
	}}))
}

func (f *adoptFixture) setNode(node, status string) {
	f.t.Helper()
	_, err := f.admin.Exec(f.ctx, `UPDATE nodes SET status = $2 WHERE id = $1::uuid`, node, status)
	f.must(err)
}

func (f *adoptFixture) assigned() (node string) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `SELECT assigned_node_id::text FROM workload_replicas WHERE id = $1::uuid`, f.replica).Scan(&node))
	return node
}

// moved leaves the replica on a second node, with its first container on f.node, which is offline.
func (f *adoptFixture) moved() (second string) {
	f.t.Helper()
	second = f.addNode("node-2")
	f.setNode(f.node, "offline")
	_, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if f.assigned() != second {
		f.t.Fatal("the replica did not move")
	}
	return second
}

func (f *adoptFixture) mustRemove(node, replica string) db.DesiredWorkload {
	f.t.Helper()
	items := f.plan(node)
	if len(items) != 1 || items[0].ID != replica || items[0].Action != "stop" || items[0].KeepContainer {
		f.t.Fatalf("plan of the old node = %+v, want one removal", items)
	}
	return items[0]
}

// A node that comes back removes its old copy, but only when the new one works (#501).
func TestMovedReplicaIsRemovedFromTheOldNode(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.moved()
	f.setNode(f.node, "online")
	if items := f.plan(f.node); len(items) != 0 {
		t.Fatalf("removal before the new copy runs: %+v", items)
	}
	// A late report of the old node says nothing about the new copy.
	f.reportFrom(f.node, f.replica, "running", "c1", f.row().Generation)
	if got := f.row(); got.Status != "deploying" || got.ContainerID != "" {
		t.Fatalf("the old node changed the new copy: %+v", got)
	}

	f.reportFrom(second, f.replica, "running", "c2", f.row().Generation)
	order := f.mustRemove(f.node, f.replica)
	// Docker refuses once: the order stays.
	f.reportFrom(f.node, f.replica, "failed", "c1", order.DesiredGeneration)
	f.mustRemove(f.node, f.replica)
	f.reportFrom(f.node, f.replica, "stopped", "", order.DesiredGeneration)
	if items := f.plan(f.node); len(items) != 0 {
		t.Fatalf("removal after the confirmation: %+v", items)
	}
	if got := f.row(); got.Status != "running" || got.ContainerID != "c2" {
		t.Fatalf("the new copy changed: %+v", got)
	}
}

func TestDeleteWaitsForTheOldNode(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.moved()
	f.reportFrom(second, f.replica, "running", "c2", f.row().Generation)
	f.must(db.DeleteWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	f.reportFrom(second, f.replica, "stopped", "", f.row().Generation)

	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	status := func() string {
		items, err := db.ListWorkloads(f.ctx, f.app, f.org, project, "")
		f.must(err)
		for _, item := range items {
			if item.ID == f.workload {
				return item.Status
			}
		}
		return "gone"
	}
	if got := status(); got != "deleting" {
		t.Fatalf("status = %q while the old copy may run", got)
	}
	_, err := f.admin.Exec(f.ctx, `UPDATE workloads SET updated_at = NOW() - interval '1 hour' WHERE id = $1::uuid`, f.workload)
	f.must(err)
	if got := status(); got != db.WorkloadStatusOrphaned {
		t.Fatalf("status = %q with the old node offline", got)
	}
	f.setNode(f.node, "online")
	order := f.mustRemove(f.node, f.replica)
	f.reportFrom(f.node, f.replica, "stopped", "", order.DesiredGeneration)
	if got := status(); got != "gone" {
		t.Fatalf("status = %q after both nodes confirmed", got)
	}
}

// The first node gets the replica again: its container is no longer a leftover.
func TestReplicaThatReturnsIsNotRemoved(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.moved()
	f.setNode(f.node, "online")
	f.setNode(second, "offline")
	_, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if f.assigned() != f.node {
		t.Fatal("the replica did not return")
	}
	f.reportFrom(f.node, f.replica, "running", "c3", f.row().Generation)
	for _, item := range f.plan(f.node) {
		if item.Action == "stop" {
			t.Fatalf("the current copy would be removed: %+v", item)
		}
	}
	f.setNode(second, "online")
	f.mustRemove(second, f.replica)
}

// The first node gets the replica back before it confirms that it removed its old copy (#587). That
// confirmation is not about the new copy, so the second node keeps the only one that works.
func TestLateRemovalReportKeepsTheWorkingCopy(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.moved()
	f.reportFrom(second, f.replica, "running", "c2", f.row().Generation)
	f.setNode(f.node, "online")
	removal := f.mustRemove(f.node, f.replica)
	f.setNode(second, "offline")
	_, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if f.assigned() != f.node {
		t.Fatal("the replica did not return")
	}

	f.reportFrom(f.node, f.replica, "stopped", "", removal.DesiredGeneration)
	if got := f.row(); got.Status != "deploying" {
		t.Fatalf("the old removal changed the new copy: %+v", got)
	}
	f.setNode(second, "online")
	if items := f.plan(second); len(items) != 0 {
		t.Fatalf("the only working copy would be removed: %+v", items)
	}
	f.reportFrom(f.node, f.replica, "running", "c3", f.row().Generation)
	f.mustRemove(second, f.replica)
}

// A deploy can choose another node while the first one is healthy.
func TestDeployOnAnotherNodeRemovesTheOldCopy(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.addNode("node-2")
	_, err := f.admin.Exec(f.ctx, `UPDATE nodes SET cordoned = TRUE WHERE id = $1::uuid`, f.node)
	f.must(err)
	f.deploy()
	if f.assigned() != second {
		t.Fatal("the replica did not move")
	}
	f.reportFrom(second, f.replica, "running", "c2", f.row().Generation)
	f.mustRemove(f.node, f.replica)
}

func TestScaleDownRemovesTheContainer(t *testing.T) {
	f := newAdoptFixture(t)
	scale := func(count int32) {
		workload, err := db.GetWorkload(f.ctx, f.app, f.org, f.workload)
		f.must(err)
		workload.ReplicaCount = count
		_, err = db.UpdateWorkload(f.ctx, f.app, f.org, workload, db.AuditActor{})
		f.must(err)
	}
	scale(2)
	f.deploy()
	var extra string
	f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM workload_replicas WHERE workload_id = $1::uuid AND replica_index = 1`, f.workload).Scan(&extra))
	f.ack("running", "c1")
	f.reportFrom(f.node, extra, "running", "c2", 1)
	scale(1)
	removed, generation := false, int64(0)
	for _, item := range f.plan(f.node) {
		if item.ID == extra {
			generation = item.DesiredGeneration
			removed = item.Action == "stop" && !item.KeepContainer
		} else if item.Action == "stop" {
			t.Fatalf("the remaining replica would stop: %+v", item)
		}
	}
	if !removed {
		t.Fatal("nobody removes the container of the extra replica")
	}
	f.reportFrom(f.node, extra, "stopped", "", generation)
	if items := f.plan(f.node); len(items) != 1 || items[0].ID != f.replica {
		t.Fatalf("plan after the confirmation: %+v", items)
	}
}

// Until the old container is gone, its port is not free on that node.
func TestPortOfALeftoverIsNotFree(t *testing.T) {
	f := newAdoptFixture(t)
	var old, next int32
	f.must(f.admin.QueryRow(f.ctx, `SELECT host_port FROM workload_replicas WHERE id = $1::uuid`, f.replica).Scan(&old))
	f.moved()
	port, err := db.ClaimHostPort(f.ctx, f.app, f.org, f.addWorkload("later"), 0)
	f.must(err)
	f.must(f.admin.QueryRow(f.ctx, `SELECT host_port FROM workload_replicas WHERE id = $1::uuid`, f.replica).Scan(&next))
	if port == old || port == next {
		t.Fatalf("claimed %d; the old copy has %d and the new one %d", port, old, next)
	}
}

// An app that runs but is not ready leaves a dead or draining node like any other (#526).
func TestUnreadyReplicaLeavesItsNode(t *testing.T) {
	unready := func(f *adoptFixture) {
		f.t.Helper()
		f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, f.node, []db.ObservedWorkload{{
			ID: f.replica, Status: "unready", ContainerID: "c1", ObservedGeneration: f.row().Generation,
		}}))
		if got := f.row(); got.Status != "unready" || got.Action != "none" {
			f.t.Fatalf("fixture: %+v", got)
		}
	}
	reschedule := func(f *adoptFixture) {
		f.t.Helper()
		_, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
		f.must(err)
	}

	t.Run("offline", func(t *testing.T) {
		f := newAdoptFixture(t)
		unready(f)
		f.moved()
	})
	t.Run("healthy node", func(t *testing.T) {
		f := newAdoptFixture(t)
		unready(f)
		f.addNode("node-2")
		reschedule(f)
		if f.assigned() != f.node || f.row().Action != "none" {
			t.Fatalf("a replica on a healthy node moved: %+v", f.row())
		}
	})
	t.Run("volume", func(t *testing.T) {
		f := newAdoptFixture(t)
		unready(f)
		f.addNode("node-2")
		f.setNode(f.node, "offline")
		_, err := f.admin.Exec(f.ctx, `UPDATE workloads SET volume_mounts = '[{"name":"data","mount_path":"/data"}]' WHERE id = $1::uuid`, f.workload)
		f.must(err)
		reschedule(f)
		if f.assigned() != f.node {
			t.Fatal("a replica with a volume moved away from its data")
		}
	})
	t.Run("drain", func(t *testing.T) {
		f := newAdoptFixture(t)
		unready(f)
		second := f.addNode("node-2")
		_, err := db.SetNodeDrain(f.ctx, f.app, f.org, f.node, true, db.AuditActor{})
		f.must(err)
		if f.assigned() != second {
			t.Fatal("the replica stayed on the draining node")
		}
	})
}

// An application deleted while the agent worked does not reject the report of the others (#314).
func TestReportWithADeletedReplicaSavesTheOthers(t *testing.T) {
	f := newAdoptFixture(t)
	f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, f.node, []db.ObservedWorkload{
		{ID: "00000000-0000-4000-8000-000000000001", Status: "running", LogLines: []string{"bye"}},
		{ID: f.replica, Status: "failed", Message: "saved", ObservedGeneration: f.row().Generation},
	}))
	if got := f.row().Status; got != "failed" {
		t.Fatalf("status = %s, want failed", got)
	}
}

// A node only reports the apps that it has, also with the identifier of the app instead of the one of its replica (#678).
func TestANodeDoesNotReportTheAppOfAnother(t *testing.T) {
	f := newAdoptFixture(t)
	f.deploy()
	other := f.addNode("other")
	status := func() (status string) {
		f.must(f.admin.QueryRow(f.ctx, `SELECT status FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&status))
		return status
	}
	before := status()
	f.reportFrom(other, f.workload, "failed", "c9", 99)
	if after := status(); after != before {
		t.Fatalf("another node changed the app from %s to %s", before, after)
	}
	f.reportFrom(f.node, f.workload, "failed", "c9", 99)
	if after := status(); after == before {
		t.Fatalf("its own node cannot report it: %s", after)
	}
}
