package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// adoptFixture is one deployed replica on one online node, driven through the public API.
type adoptFixture struct {
	t                            *testing.T
	ctx                          context.Context
	admin, app                   *pgxpool.Pool
	org, node, workload, replica string
}

type replicaRow struct {
	Status, Action, ContainerID string
	Generation                  int64
}

func newAdoptFixture(t *testing.T) *adoptFixture {
	t.Helper()
	migrationURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if migrationURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	ctx := context.Background()
	if err := db.Migrate(migrationURL); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	f := &adoptFixture{t: t, ctx: ctx}
	var err error
	if f.admin, err = db.Open(ctx, migrationURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.admin.Close)
	// The app role has no BYPASSRLS: adoption must work under tenant policies.
	if f.app, err = db.Open(ctx, appURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.app.Close)

	org, user := seedTenant(t, ctx, f.admin, t.Name(), t.Name()+time.Now().Format("150405.000000")+"@example.com")
	f.org = org
	actor := db.AuditActor{UserID: user, Email: "owner@example.com"}
	project, err := db.CreateProject(ctx, f.app, org, "adopt", actor)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	f.node = f.addNode("node-1")
	workload, err := db.CreateWorkload(ctx, f.app, org, db.Workload{
		ProjectID: project.ID, Name: "web", ImageOrSource: "nginx:1", Runtime: "container",
		MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1,
	}, actor)
	if err != nil {
		t.Fatalf("workload: %v", err)
	}
	f.workload = workload.ID
	f.deploy()
	if err := f.admin.QueryRow(ctx, `SELECT id::text FROM workload_replicas WHERE workload_id = $1::uuid`, f.workload).Scan(&f.replica); err != nil {
		t.Fatal(err)
	}
	f.ack("running", "c1")
	return f
}

func (f *adoptFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *adoptFixture) addNode(name string) (id string) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `
		INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb, cpu_cores)
		VALUES ($1::uuid, $2, decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, 8192, 8192, 4)
		RETURNING id::text`, f.org, name).Scan(&id))
	return id
}

func (f *adoptFixture) deploy() {
	f.t.Helper()
	_, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, f.workload, 80, db.AuditActor{})
	f.must(err)
}

func (f *adoptFixture) row() (r replicaRow) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `
		SELECT status, desired_action, container_id, desired_generation
		FROM workload_replicas WHERE id = $1::uuid`, f.replica).Scan(&r.Status, &r.Action, &r.ContainerID, &r.Generation))
	return r
}

func (f *adoptFixture) report(status, container string, generation int64) {
	f.t.Helper()
	f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, f.node, []db.ObservedWorkload{{
		ID: f.replica, Status: status, ContainerID: container, ObservedGeneration: generation, Ready: true,
	}}))
}

func (f *adoptFixture) ack(status, container string) {
	f.t.Helper()
	f.report(status, container, f.row().Generation)
}

func (f *adoptFixture) adopt(boot string, seq int64, replica db.ObservedReplica) bool {
	f.t.Helper()
	replica.ReplicaID = f.replica
	ok, err := db.AdoptNodeInventory(f.ctx, f.app, f.org, f.node, db.NodeInventory{
		BootID: boot, Sequence: seq,
		// Labels are free text on the node: garbage must not break the heartbeat.
		Replicas: []db.ObservedReplica{{ReplicaID: "not-a-uuid", State: "running"}, replica},
	})
	f.must(err)
	return ok
}

func (f *adoptFixture) desired() db.DesiredWorkload {
	f.t.Helper()
	items, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, f.node)
	f.must(err)
	if len(items) != 1 {
		f.t.Fatalf("desired = %+v", items)
	}
	return items[0]
}

func (f *adoptFixture) set(sql string) {
	f.t.Helper()
	_, err := f.admin.Exec(f.ctx, `UPDATE workload_replicas SET `+sql+` WHERE id = $1::uuid`, f.replica)
	f.must(err)
}

func TestAdoptInventory(t *testing.T) {
	f := newAdoptFixture(t)
	before := f.row()
	if before.Status != "running" || before.Action != "none" {
		t.Fatalf("fixture: %+v", before)
	}
	gen := before.Generation

	// The control plane lost track: it says failed, the container runs fine.
	f.set(`status = 'failed', container_id = '', last_error = 'docker daemon restarting'`)
	if !f.adopt("boot-a", 1, db.ObservedReplica{State: "running", ContainerID: "c1", Generation: gen}) {
		t.Fatal("first inventory rejected")
	}
	if got := f.row(); got != before {
		t.Fatalf("adopt must restore observed and leave desired alone: %+v, want %+v", got, before)
	}

	for _, tc := range []struct {
		name string
		boot string
		seq  int64
		want bool
	}{
		{"same sequence", "boot-a", 1, false},
		{"newer sequence", "boot-a", 3, true},
		{"late sequence", "boot-a", 2, false},
		{"agent restarted", "boot-b", 1, true},
		{"late inventory of the previous process", "boot-a", 99, false},
	} {
		container := "c-" + tc.name
		previous := f.row().ContainerID
		ok := f.adopt(tc.boot, tc.seq, db.ObservedReplica{State: "running", ContainerID: container, Generation: gen})
		want := previous
		if tc.want {
			want = container
		}
		if got := f.row(); ok != tc.want || got.ContainerID != want || got.Generation != gen || got.Action != "none" {
			t.Fatalf("%s: accepted=%v row=%+v", tc.name, ok, got)
		}
	}
}

func TestAdoptInventoryDoesNotHideState(t *testing.T) {
	f := newAdoptFixture(t)
	gen := f.row().Generation
	seq := int64(0)
	adopt := func(state string, generation int64, restarts int32) replicaRow {
		seq++
		f.adopt("boot", seq, db.ObservedReplica{State: state, ContainerID: "c1", Generation: generation, RestartCount: restarts})
		return f.row()
	}

	// Self-heal only sends replicas believed to be running, so this must stay "running".
	if got := adopt("stopped", gen, 0); got.Status != "running" {
		t.Fatalf("stopped container: %+v", got)
	}
	f.set(`status = 'failed'`)
	if got := adopt("running", gen, 3); got.Status != "failed" {
		t.Fatalf("crash loop: %+v", got)
	}
	if got := adopt("running", gen-1, 0); got.Status != "failed" {
		t.Fatalf("previous container after a failed deploy: %+v", got)
	}
	f.set(`status = 'stopped', desired_action = 'stop'`)
	if got := adopt("running", gen, 0); got.Status != "stopped" || got.Action != "stop" {
		t.Fatalf("stop in progress: %+v", got)
	}
}

func TestStopKeepsContainerAndDeleteRemovesIt(t *testing.T) {
	f := newAdoptFixture(t)
	f.addNode("node-2") // empty, so the spread strategy would prefer it
	f.must(db.StopWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	if got := f.desired(); got.Action != "stop" || !got.KeepContainer {
		t.Fatalf("stop: %+v", got)
	}
	stopGeneration := f.row().Generation
	f.ack("stopped", "c1")
	if got := f.row(); got.ContainerID != "c1" || got.Action != "none" {
		t.Fatalf("after stop: %+v", got)
	}

	f.deploy()
	if got := f.desired(); got.Action != "run" { // desired() also proves it is still on node-1
		t.Fatalf("start: %+v", got)
	}
	f.ack("running", "c1")

	f.must(db.DeleteWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	if got := f.desired(); got.Action != "stop" || got.KeepContainer {
		t.Fatalf("delete: %+v", got)
	}
	// Late ack of the earlier stop, where the container was kept.
	f.report("stopped", "c1", stopGeneration)
	if got := f.row(); got.Action != "stop" || got.Status != "deleting" {
		t.Fatalf("stale ack completed the delete: %+v", got)
	}
	f.ack("stopped", "")
	var left int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&left))
	if left != 0 {
		t.Fatal("workload not purged after the current ack")
	}
}

func TestDrainRemovesKeptContainer(t *testing.T) {
	f := newAdoptFixture(t)
	f.must(db.StopWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	f.ack("stopped", "c1")
	_, err := db.SetNodeDrain(f.ctx, f.app, f.org, f.node, true, db.AuditActor{})
	f.must(err)
	_, err = db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if got := f.desired(); got.Action != "stop" || got.KeepContainer {
		t.Fatalf("drain: %+v", got)
	}
	// The agent confirms it is gone: only now may the replica leave the node.
	f.ack("stopped", "")
	if got := f.row(); got.ContainerID != "" || got.Action != "none" {
		t.Fatalf("after ack: %+v", got)
	}
}

func TestVolumeOpDoesNotWakeStoppedReplica(t *testing.T) {
	f := newAdoptFixture(t)
	f.must(db.StopWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	f.ack("stopped", "c1")
	_, err := f.admin.Exec(f.ctx, `UPDATE workloads SET volume_pending_op = '{"id":"1","op":"backup","name":"data"}' WHERE id = $1::uuid`, f.workload)
	f.must(err)
	if got := f.desired(); got.Action != "stop" || !got.KeepContainer {
		t.Fatalf("volume op on a stopped replica: %+v", got)
	}
}
