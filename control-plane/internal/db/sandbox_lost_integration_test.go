package db_test

import (
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxesOfALostNode(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Lost", "lost-"+stamp+"@example.com")
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	node := func(name, status string, tiers []string, seen string) string {
		return one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, memory_total_mb, memory_free_mb, last_seen_at)
			VALUES ($1::uuid, $2, decode(md5($3), 'hex'), $4, TRUE, $5, TRUE, 8000, 8000, NOW() - $6::interval) RETURNING id::text`, org, name, name+stamp, status, tiers, seen)
	}
	lost := node("lost", "offline", []string{"container", "gvisor"}, "20 minutes")
	weak := node("weak", "online", []string{"container"}, "1 second")
	sandbox := func(name, state string) string {
		return one(`INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, state, tier, generation)
			VALUES ($1::uuid, $2::uuid, $3, 'blank', 600, 1, 128, 'restricted', NOW() + INTERVAL '10 minutes', $4::uuid, $5, 'gvisor', 3) RETURNING id::text`, org, project, name, lost, state)
	}
	running := sandbox("running", "running")
	sandbox("stopped", "stopped")

	item, err := db.GetSandbox(ctx, pools.app, org, running)
	if err != nil || item.StateMessage != "its node does not answer" {
		t.Fatalf("%+v %v", item, err)
	}
	move := func(connected ...string) []db.Sandbox {
		t.Helper()
		moved, err := db.MoveLostSandboxes(ctx, pools.app, org, connected)
		if err != nil {
			t.Fatal(err)
		}
		return moved
	}
	if moved := move(weak); moved != nil {
		t.Errorf("nobody asked for it: %v", moved)
	}
	t.Setenv("NORIX_SANDBOX_NODE_LOSS_MINUTES", "30")
	strong := node("strong", "online", []string{"container", "gvisor"}, "1 second")
	if moved := move(weak, strong); moved != nil {
		t.Errorf("before its time: %v", moved)
	}
	t.Setenv("NORIX_SANDBOX_NODE_LOSS_MINUTES", "10")
	if moved := move(weak); moved != nil {
		t.Errorf("with less isolation: %v", moved)
	}
	if moved := move(weak, strong); len(moved) != 1 || moved[0].ID != running || moved[0].NodeName != "strong" {
		t.Errorf("moved: %+v", moved)
	}
	wanted, err := db.WantedSandboxes(ctx, pools.app, org, strong)
	if err != nil || len(wanted) != 1 || !wanted[0].Fresh || wanted[0].Tier != "gvisor" {
		t.Errorf("the new node: %+v %v", wanted, err)
	}
	if wanted, _ := db.WantedSandboxes(ctx, pools.app, org, lost); len(wanted) != 1 || wanted[0].Want != "stop" {
		t.Errorf("the old node: %+v", wanted)
	}
	if moved := move(weak, strong); moved != nil {
		t.Errorf("twice: %v", moved)
	}
}
