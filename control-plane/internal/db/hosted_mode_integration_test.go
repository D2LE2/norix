package db_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Hosted mode runs nothing on the server of the panel, and does not delete what is there (#677).
func TestHostedModeUsesOnlyOtherNodes(t *testing.T) {
	f := newAdoptFixture(t)
	_, err := f.admin.Exec(f.ctx, `UPDATE nodes SET created_at = NOW() - INTERVAL '1 minute' WHERE id = $1::uuid`, f.node)
	f.must(err)
	key := "installer-" + f.org
	t.Setenv(db.BootstrapJoinTokenEnv, key)
	join := func(plain, name string) (db.Node, error) {
		node, _, err := db.EnrollNode(f.ctx, f.admin, auth.HashSessionToken(plain), auth.HashSessionToken(name+f.org), name,
			db.NodeCapabilities{Hostname: name, CPUCores: 4, MemoryTotalMB: 64000, DockerSocket: true})
		return node, err
	}
	allow := func(plain string) {
		_, err := f.admin.Exec(f.ctx, `INSERT INTO join_tokens (organization_id, token_hash, expires_at) VALUES ($1::uuid, $2, NOW() + INTERVAL '1 hour')`,
			f.org, auth.HashSessionToken(plain))
		f.must(err)
	}
	allow(key)
	panel, err := join(key, "norix-1")
	f.must(err)
	t.Setenv(db.EmbeddedRuntimeEnv, "1")
	local, err := db.EnsureLocalNode(f.ctx, f.app, f.org, db.NodeCapabilities{Hostname: "cp", CPUCores: 4, MemoryTotalMB: 64000, DockerSocket: true})
	f.must(err)
	_, err = f.admin.Exec(f.ctx, `UPDATE workload_replicas SET assigned_node_id = $2::uuid WHERE id = $1::uuid`, f.replica, panel.ID)
	f.must(err)

	t.Setenv(db.HostedModeEnv, "1")
	inUse, err := db.PauseNodesOnPanelServer(f.ctx, f.app, f.org)
	f.must(err)
	if len(inUse) != 1 || inUse[0].ID != panel.ID || inUse[0].Things != 1 {
		t.Fatalf("still in use: %+v", inUse)
	}
	if f.assigned() != panel.ID || f.row().ContainerID != "c1" || f.row().Action == "stop" {
		t.Fatal("hosted mode touched an app that was already there")
	}
	home, err := db.GetHome(f.ctx, f.app, f.org)
	f.must(err)
	if last := home.Attention[len(home.Attention)-1]; last.Kind != "panel_server" || last.ID != panel.ID {
		t.Fatalf("the home page does not say it: %+v", home.Attention)
	}
	if db.EmbeddedRuntimeEnabled() {
		t.Fatal("the embedded runtime is still on")
	}
	if _, err := db.EnsureLocalNode(f.ctx, f.app, f.org, db.NodeCapabilities{}); !errors.Is(err, db.ErrPanelServerNode) {
		t.Fatalf("the panel is a node again: %v", err)
	}

	for range 3 {
		node, err := db.PickOnlineNode(f.ctx, f.app, f.org)
		f.must(err)
		if node.ID != f.node {
			t.Fatalf("chose %s", node.Name)
		}
	}
	// A paused node does not take the work that has no node, either.
	var build string
	f.must(f.admin.QueryRow(f.ctx, `INSERT INTO builds (organization_id, workload_id, git_url, git_ref, dockerfile_path, status)
		VALUES ($1::uuid, $2::uuid, 'https://example.com/a.git', 'main', 'Dockerfile', 'pending') RETURNING id::text`, f.org, f.workload).Scan(&build))
	if n, err := db.ReclaimPendingBuilds(f.ctx, f.app, f.org, panel.ID); err != nil || n != 0 {
		t.Fatalf("the server of the panel took %d builds, %v", n, err)
	}
	if n, err := db.ReclaimPendingBuilds(f.ctx, f.app, f.org, f.node); err != nil || n != 1 {
		t.Fatalf("the other node took %d builds, %v", n, err)
	}

	for _, id := range []string{panel.ID, local.ID} {
		if _, err := db.SetNodeCordon(f.ctx, f.app, f.org, id, false, db.AuditActor{}); !errors.Is(err, db.ErrPanelServerNode) {
			t.Errorf("uncordon: %v", err)
		}
		if _, err := db.SetNodeDrain(f.ctx, f.app, f.org, id, false, db.AuditActor{}); !errors.Is(err, db.ErrPanelServerNode) {
			t.Errorf("undrain: %v", err)
		}
	}
	if _, err := join(key, "again"); !errors.Is(err, db.ErrPanelServerNode) {
		t.Errorf("the agent of the installer joined: %v", err)
	}
	other := "other-" + time.Now().Format(time.RFC3339Nano)
	allow(other)
	if _, err := join(other, "worker"); err != nil {
		t.Errorf("another node cannot join: %v", err)
	}

	_, err = f.admin.Exec(f.ctx, `UPDATE nodes SET status = 'offline' WHERE organization_id = $1::uuid AND id <> ALL($2::uuid[])`, f.org, []string{panel.ID, local.ID})
	f.must(err)
	if _, err := db.PickOnlineNode(f.ctx, f.app, f.org); err == nil || !strings.Contains(err.Error(), "connect one in Nodes") {
		t.Errorf("without other nodes: %v", err)
	}
	t.Setenv(db.HostedModeEnv, "")
	if _, err := db.SetNodeCordon(f.ctx, f.app, f.org, panel.ID, false, db.AuditActor{}); err != nil {
		t.Errorf("after turning it off: %v", err)
	}
}
