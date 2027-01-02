package db_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxCheckpoints(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Checkpoints", "checkpoints-"+stamp+"@example.com")
	other, _ := seedTenant(t, ctx, pools.admin, "Other", "other-checkpoints-"+stamp+"@example.com")
	insert := func(sql string, args ...any) (id string) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	project := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'lab') RETURNING id::text`, org)
	node := insert(`INSERT INTO nodes (organization_id, name, token_hash) VALUES ($1::uuid, 'one', decode(md5(random()::text), 'hex')) RETURNING id::text`, org)
	id := insert(`INSERT INTO sandboxes (organization_id, project_id, name, expires_at, node_id, state, tier, template, cpu, memory_mb, disk_mb) VALUES ($1::uuid, $2::uuid, 'lab', NOW() + INTERVAL '1 hour', $3::uuid, 'running', 'gvisor', 'blank', 1, 64, 64) RETURNING id::text`, org, project, node)
	sandbox := func() db.Sandbox {
		t.Helper()
		item, err := db.GetSandbox(ctx, pools.app, org, id)
		must(err)
		return item
	}
	add := func(label string, keep int32) (db.SandboxSnapshot, error) {
		made, err := db.AddCheckpoint(ctx, pools.app, org, sandbox(), label, map[string]string{"n": label}, false)
		if err != nil {
			return made, err
		}
		made, err = db.EndSandboxSnapshot(ctx, pools.app, org, made.ID, 10, "")
		must(err)
		must(db.EndCheckpoint(ctx, pools.app, org, made, keep))
		return made, nil
	}
	refused := func(what string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", what, err)
		}
	}

	first, err := add("first", 0)
	must(err)
	_, _, err = db.RestoreCheckpoint(ctx, pools.app, org, id, "")
	refused("an old agent", err, "update it in Nodes")
	must(db.SetNodeSandboxes(ctx, pools.app, org, node, []string{"gvisor"}, "", "", true, true, true, true, true))

	item, to, err := db.RestoreCheckpoint(ctx, pools.app, org, id, "")
	must(err)
	wanted, err := db.WantedSandboxes(ctx, pools.app, org, node)
	must(err)
	if to.ID != first.ID || item.State != "creating" || len(wanted) != 1 || !wanted[0].Restore || wanted[0].Fresh || wanted[0].Image != "norix-snapshot:"+first.ID || wanted[0].Generation != item.Generation {
		t.Errorf("for its node: %+v %+v", item, wanted)
	}
	_, _, err = db.RestoreCheckpoint(ctx, pools.app, org, id, "")
	refused("twice at once", err, "creating")
	_, err = db.DeleteCheckpoint(ctx, pools.app, org, first.ID)
	refused("while it goes back", err, "is starting from this checkpoint")
	must(db.ReportSandbox(ctx, pools.app, org, node, id, item.Generation, "running", ""))
	_, err = db.MoveSandbox(ctx, pools.app, org, id, "stopping")
	must(err)
	must(db.ReportSandbox(ctx, pools.app, org, node, id, item.Generation, "stopped", ""))
	_, err = db.MoveSandbox(ctx, pools.app, org, id, "creating")
	must(err)
	if wanted, err = db.WantedSandboxes(ctx, pools.app, org, node); err != nil || wanted[0].Restore {
		t.Errorf("the next start goes back again: %+v %v", wanted, err)
	}
	must(db.ReportSandbox(ctx, pools.app, org, node, id, sandbox().Generation, "running", ""))

	// Of its organization, and only so many. None goes away without somebody who says it.
	if all, err := db.ListCheckpoints(ctx, pools.app, other, id); err != nil || len(all) != 0 {
		t.Errorf("another organization: %v %v", all, err)
	}
	_, err = db.DeleteCheckpoint(ctx, pools.app, other, first.ID)
	refused("another organization", err, "does not exist")
	_, _, err = db.RestoreCheckpoint(ctx, pools.app, other, id, first.ID)
	refused("another organization", err, "not found")
	_, err = add(strings.Repeat("x", 201), 0)
	refused("a long label", err, "at most 200 letters")
	for i := 1; i < db.MaxCheckpoints; i++ {
		_, err := add(fmt.Sprint(i), 0)
		must(err)
	}
	_, err = add("one more", 0)
	refused("too many", err, "delete some")
	if all, err := db.ListSandboxSnapshots(ctx, pools.app, org, ""); err != nil || len(all) != 0 {
		t.Errorf("they are in the list of the copies: %v %v", all, err)
	}
	t.Setenv("NORIX_SANDBOX_SNAPSHOT_GB", "1")
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_snapshots SET size_bytes = 1 << 30 WHERE id = $1::uuid`, first.ID)
	must(err)
	_, err = db.AddSandboxSnapshot(ctx, pools.app, org, sandbox(), "copy", false, false, 0)
	refused("their space is the one of the copies", err, "delete some")

	// They end with their sandbox.
	_, err = db.MoveSandbox(ctx, pools.app, org, id, "deleted")
	must(err)
	_, err = db.EndOldSnapshots(ctx, pools.app, org)
	must(err)
	if all, err := db.ListCheckpoints(ctx, pools.app, org, id); err != nil || len(all) != 0 {
		t.Errorf("after the sandbox: %d %v", len(all), err)
	}
}
