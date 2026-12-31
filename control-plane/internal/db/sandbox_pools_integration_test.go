package db_test

import (
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxPools(t *testing.T) {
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
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Pools", "pools-"+stamp+"@example.com")
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	node := one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, cpu_cores, memory_total_mb, memory_free_mb, last_seen_at)
		VALUES ($1::uuid, 'one', decode(md5($2), 'hex'), 'online', TRUE, '{container}', TRUE, 4, 1000, 1000, NOW()) RETURNING id::text`, org, "pool"+stamp)
	nodes := []string{node}
	like := func(name string, memory int32) db.Sandbox {
		wanted, err := db.NormalizeSandbox(db.Sandbox{ProjectID: project, Name: name, Template: "python", Isolation: "allow-container", MemoryMB: memory, Env: map[string]string{"A": name}})
		must(err)
		return wanted
	}
	pool := func() db.SandboxPool {
		t.Helper()
		all, err := db.ListSandboxPools(ctx, pools.app, org, project)
		must(err)
		if len(all) != 1 {
			t.Fatalf("pools: %+v", all)
		}
		return all[0]
	}
	fill := func() int {
		t.Helper()
		_, err := db.FillSandboxPools(ctx, pools.app, org, nodes)
		must(err)
		wanted, err := db.WantedSandboxes(ctx, pools.app, org, node)
		must(err)
		return len(wanted)
	}
	start := func() {
		if _, err := pools.admin.Exec(ctx, `UPDATE sandboxes SET state = 'running' WHERE organization_id = $1::uuid AND state = 'creating'`, org); err != nil {
			t.Fatal(err)
		}
	}
	create := func(item db.Sandbox) db.Sandbox {
		t.Helper()
		made, err := db.CreateSandboxOnNode(ctx, pools.app, org, item, map[string]string{"KEY": "secret"}, nodes)
		must(err)
		return made
	}

	must(db.SetSandboxPool(ctx, pools.app, org, like("x", 100), "python", 2))
	if got := fill(); got != 2 {
		t.Fatalf("%d in the node, and the pool is of 2: %+v", got, pool())
	}
	if got := fill(); got != 2 {
		t.Errorf("again: %d", got)
	}
	if people, _ := db.ListSandboxes(ctx, pools.app, org, project); len(people) != 0 {
		t.Errorf("a person sees them: %+v", people)
	}
	// Not ready yet: it is another one.
	if made := create(like("early", 100)); made.State != db.SandboxCreating || pool().Misses != 1 {
		t.Errorf("before they are ready: %+v %+v", made, pool())
	}
	start()
	made := create(like("mine", 100))
	if made.State != db.SandboxRunning || made.Name != "mine" || made.Env["A"] != "mine" || len(made.SecretNames) != 1 || made.TTLSeconds != 3600 || time.Until(made.ExpiresAt) > time.Hour+time.Minute {
		t.Errorf("one that was ready: %+v", made)
	}
	if it := pool(); it.Hits != 1 || it.Ready != 1 {
		t.Errorf("pool: %+v", it)
	}
	if other := create(like("larger", 120)); other.State != db.SandboxCreating || pool().Misses != 1 {
		t.Errorf("another size: %+v %+v", other, pool())
	}
	if got := fill(); got != 5 {
		t.Errorf("%d in the node, and not 5", got)
	}

	// Who asks comes before the ones that wait.
	big := create(like("big", 600))
	if big.State != db.SandboxCreating {
		t.Errorf("big: %+v", big)
	}
	if got := fill(); got != 4 || !strings.Contains(pool().Message, "no node has room") {
		t.Errorf("a full node: %d %+v", got, pool())
	}
	must(db.DestroySandbox(ctx, pools.app, org, big.ID))
	if got := fill(); got != 5 || pool().Message != "" {
		t.Errorf("with room again: %d %+v", got, pool())
	}
	must(db.SetSandboxPool(ctx, pools.app, org, like("x", 100), "python", 0))
	if got := fill(); got != 3 {
		t.Errorf("without a pool: %d", got)
	}
}
