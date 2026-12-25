package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Without the embedded runtime nothing starts containers on the control plane, although its machine
// has Docker (#536).
func TestLocalNodeWithoutRuntimeGetsNoReplicas(t *testing.T) {
	f := newAdoptFixture(t)
	docker := db.NodeCapabilities{Hostname: "cp", CPUCores: 2, MemoryTotalMB: 64000, DockerSocket: true, ContainerdSocket: true}

	t.Setenv(db.EmbeddedRuntimeEnv, "1")
	local, err := db.EnsureLocalNode(f.ctx, f.app, f.org, docker)
	f.must(err)
	if !local.Capabilities.DockerSocket {
		t.Fatal("the embedded runtime needs the socket of the local node")
	}
	t.Setenv(db.EmbeddedRuntimeEnv, "")
	local, err = db.EnsureLocalNode(f.ctx, f.app, f.org, docker)
	f.must(err)
	if local.Capabilities.DockerSocket || local.Capabilities.ContainerdSocket {
		t.Fatalf("the local node offers a runtime that is off: %+v", local.Capabilities)
	}

	// Two deploys in a row: the second one finds the node of the agent busy.
	f.deploy()
	f.deploy()
	if f.assigned() != f.node {
		t.Fatal("the replica went to the control plane")
	}

	// A replica that an earlier version left there goes back to a node that runs it.
	strand := func() {
		_, err := f.admin.Exec(f.ctx, `UPDATE workload_replicas SET assigned_node_id = $2::uuid, status = 'deploying',
			desired_action = 'run' WHERE id = $1::uuid`, f.replica, local.ID)
		f.must(err)
	}
	strand()
	_, err = db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if f.assigned() != f.node {
		t.Fatal("the replica stayed on the control plane")
	}
	var leftovers int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM replica_leftovers WHERE replica_id = $1::uuid`, f.replica).Scan(&leftovers))
	if leftovers != 0 {
		t.Fatalf("%d containers to remove from a node that runs none", leftovers)
	}

	// And it does not block a delete.
	strand()
	_, err = f.admin.Exec(f.ctx, `UPDATE workloads SET status = 'deleting' WHERE id = $1::uuid`, f.workload)
	f.must(err)
	purged, err := db.PurgeDeletingWorkloads(f.ctx, f.app, f.org)
	f.must(err)
	if purged != 1 {
		t.Fatalf("purged = %d, want 1", purged)
	}
}
