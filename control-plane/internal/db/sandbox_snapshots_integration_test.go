package db_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxSnapshots(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	reason := func(err error) db.SandboxReason {
		var problem *db.SandboxProblem
		if errors.As(err, &problem) {
			return problem.Reason
		}
		return 0
	}
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Copies", "copies-"+stamp+"@example.com")
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	other := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'other') RETURNING id::text`, org)
	node := func(name string) string {
		return one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, memory_total_mb, memory_free_mb, last_seen_at)
			VALUES ($1::uuid, $2, decode(md5($3), 'hex'), 'online', TRUE, '{container,gvisor,microvm}', TRUE, 8000, 8000, NOW()) RETURNING id::text`, org, name, name+stamp)
	}
	first, second := node("first"), node("second")
	sandbox := func(name, state, tier string) db.Sandbox {
		id := one(`INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, disk_mb, egress_mode, expires_at, node_id, state, tier)
			VALUES ($1::uuid, $2::uuid, $3, 'python', 600, 1, 128, 64, 'restricted', NOW() + INTERVAL '10 minutes', $4::uuid, $5, $6) RETURNING id::text`, org, project, name, first, state, tier)
		item, err := db.GetSandbox(ctx, pools.app, org, id)
		must(err)
		return item
	}
	vm := sandbox("vm", "running", "microvm")

	// What cannot be copied.
	secret := vm
	secret.SecretNames = []string{"KEY"}
	for name, c := range map[string]struct {
		item   db.Sandbox
		memory bool
		want   db.SandboxReason
	}{
		"the memory of one with secrets": {secret, true, db.SandboxInvalid},
		"the memory of a container":      {sandbox("weak", "running", "container"), true, db.SandboxUnsupported},
		"the memory of a stopped one":    {sandbox("stopped", "stopped", "microvm"), true, db.SandboxNotRunning},
		"one that starts":                {sandbox("starts", "creating", "microvm"), false, db.SandboxNotRunning},
	} {
		if err := db.CheckSandboxCopy(c.item, c.memory); reason(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	must(db.CheckSandboxCopy(secret, false))

	made, err := db.AddSandboxSnapshot(ctx, pools.app, org, vm, "base", true, false, 0)
	must(err)
	if _, err := db.AddSandboxSnapshot(ctx, pools.app, org, vm, "base", false, false, 0); !errors.Is(err, db.ErrInvalidSandbox) {
		t.Errorf("the same name: %v", err)
	}
	if ids, err := db.WantedSnapshots(ctx, pools.app, org, first); err != nil || len(ids) != 1 || ids[0] != made.ID {
		t.Errorf("the node keeps the one that it is making: %v %v", ids, err)
	}
	want := db.Sandbox{ProjectID: project, Name: "copy", SnapshotID: made.ID, CPU: 1, MemoryMB: 128, DiskMB: 64, TTLSeconds: 600, EgressMode: "restricted", Isolation: "require-microvm"}
	create := func(change func(*db.Sandbox), connected ...string) (db.Sandbox, error) {
		item := want
		change(&item)
		return db.CreateSandboxOnNode(ctx, pools.app, org, item, nil, connected)
	}
	same := func(*db.Sandbox) {}
	if _, err := create(same, first, second); reason(err) != db.SandboxNotRunning {
		t.Errorf("before it is ready: %v", err)
	}
	if _, err := db.DeleteSandboxSnapshot(ctx, pools.app, org, made.ID); reason(err) != db.SandboxNotRunning {
		t.Errorf("delete it before it is ready: %v", err)
	}
	made, err = db.EndSandboxSnapshot(ctx, pools.app, org, made.ID, 3<<30, "")
	must(err)
	if made.State != db.SnapshotReady || made.NodeName != "first" {
		t.Errorf("%+v", made)
	}
	for name, c := range map[string]struct {
		change func(*db.Sandbox)
		want   db.SandboxReason
	}{
		"another size of memory": {func(s *db.Sandbox) { s.MemoryMB = 256 }, db.SandboxInvalid},
		"another disk":           {func(s *db.Sandbox) { s.DiskMB = 128 }, db.SandboxInvalid},
		"another project":        {func(s *db.Sandbox) { s.ProjectID = other }, db.SandboxNotFound},
		"less isolation":         {func(s *db.Sandbox) { s.Isolation = "require-gvisor" }, db.SandboxIsolation},
	} {
		if _, err := create(c.change, first, second); reason(err) != c.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := create(same, second); reason(err) != db.SandboxNodeOffline {
		t.Errorf("without its node: %v", err)
	}
	item, err := create(same, first, second)
	must(err)
	if item.NodeName != "first" || item.Template != "python" || item.Tier != "microvm" {
		t.Errorf("%+v", item)
	}
	wanted, err := db.WantedSandboxes(ctx, pools.app, org, first)
	must(err)
	if last := wanted[len(wanted)-1]; last.Snapshot != made.ID || !last.Fresh {
		t.Errorf("what the node gets: %+v", last)
	}
	if _, err := db.DeleteSandboxSnapshot(ctx, pools.app, org, made.ID); reason(err) != db.SandboxNotRunning {
		t.Errorf("delete it while a sandbox starts from it: %v", err)
	}
	must(db.ReportSandbox(ctx, pools.app, org, first, item.ID, 1, "running", ""))

	// Pause and resume.
	paused, err := db.MoveSandbox(ctx, pools.app, org, item.ID, db.SandboxPausing)
	must(err)
	if paused.State != db.SandboxPausing || db.SandboxWanted(paused.State) != "pause" {
		t.Errorf("%+v", paused)
	}
	must(db.ReportSandbox(ctx, pools.app, org, first, item.ID, 1, "running", ""))
	if item, _ := db.GetSandbox(ctx, pools.app, org, item.ID); item.State != "pausing" {
		t.Errorf("what the node said before the pause ends it: %+v", item)
	}
	must(db.ReportSandbox(ctx, pools.app, org, first, item.ID, 2, "running", "no room"))
	if item, _ := db.GetSandbox(ctx, pools.app, org, item.ID); item.State != "running" || item.StateMessage != "no room" {
		t.Errorf("one that cannot be paused goes on: %+v", item)
	}
	if _, err := db.MoveSandbox(ctx, pools.app, org, item.ID, db.SandboxPausing); err != nil {
		t.Error(err)
	}
	must(db.ReportSandbox(ctx, pools.app, org, first, item.ID, 3, "paused", ""))
	resumed, err := db.MoveSandbox(ctx, pools.app, org, item.ID, db.SandboxCreating)
	must(err)
	if resumed.State != db.SandboxCreating || resumed.Generation != 4 {
		t.Errorf("%+v", resumed)
	}
	must(db.ReportSandbox(ctx, pools.app, org, first, item.ID, 4, "running", ""))

	// Nobody uses it: it pauses, and one with the usual setting stops.
	_, err = pools.admin.Exec(ctx, `UPDATE sandboxes SET idle_timeout_seconds = 60, last_active_at = NOW() - INTERVAL '1 hour', idle_action = CASE id::text WHEN $1 THEN 'pause' ELSE 'stop' END WHERE id::text IN ($1, $2)`, item.ID, vm.ID)
	must(err)
	_, err = db.StopIdleSandboxes(ctx, pools.app, org)
	must(err)
	for id, state := range map[string]string{item.ID: "pausing", vm.ID: "stopping"} {
		if now, _ := db.GetSandbox(ctx, pools.app, org, id); now.State != state {
			t.Errorf("nobody used it: %s, want %s", now.State, state)
		}
	}

	t.Setenv("NORIX_SANDBOX_SNAPSHOT_GB", "2")
	if _, err := db.AddSandboxSnapshot(ctx, pools.app, org, secret, "more", false, false, 0); reason(err) != db.SandboxNotRunning && reason(err) != db.SandboxQuota {
		t.Errorf("over the limit: %v", err)
	}
	if _, err := db.DeleteSandboxSnapshot(ctx, pools.app, org, made.ID); err != nil {
		t.Error(err)
	}
	if ids, _ := db.WantedSnapshots(ctx, pools.app, org, first); len(ids) != 0 {
		t.Errorf("a deleted one stays: %v", ids)
	}
	if now, _ := db.GetSandbox(ctx, pools.app, org, item.ID); now.SnapshotID != made.ID {
		t.Error("a sandbox lost where it came from")
	}

	// One that nobody finished, and one that is old.
	broken, err := db.AddSandboxSnapshot(ctx, pools.app, org, secret, "broken", false, false, 0)
	must(err)
	if _, err := db.EndSandboxSnapshot(ctx, pools.app, org, broken.ID, 0, "the disk is full"); err != nil {
		t.Fatal(err)
	}
	if items, _ := db.ListSandboxSnapshots(ctx, pools.app, org, project); len(items) != 1 || !strings.Contains(items[0].Message, "disk is full") {
		t.Errorf("%+v", items)
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_snapshots SET created_at = NOW() - INTERVAL '1 hour' WHERE organization_id = $1::uuid`, org)
	must(err)
	if count, err := db.EndOldSnapshots(ctx, pools.app, org); err != nil || count != 1 {
		t.Errorf("old ones: %d %v", count, err)
	}
}
