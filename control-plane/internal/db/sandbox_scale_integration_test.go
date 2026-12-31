package db_test

import (
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// 5000 sandboxes in 20 nodes (#445): what the panel asks the database in each visit, request and list.
func TestManySandboxesInTheDatabase(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Scale", "scale-"+stamp+"@example.com")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pools.admin.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'big') RETURNING id::text`, org)
	exec(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, cpu_cores, memory_total_mb, memory_free_mb, last_seen_at)
		SELECT $1::uuid, 'n' || i, decode(md5($2 || i), 'hex'), 'online', TRUE, '{container,microvm}', TRUE, 64, 512000, 512000, NOW() FROM generate_series(1, 20) i`, org, stamp)
	exec(`INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, tier, ports)
		SELECT $1::uuid, $2::uuid, 's' || i, 'python', 'running', 3600, 1, 256, 'restricted', NOW() + INTERVAL '1 hour', n.id, 'microvm', '[{"port":8080,"access":"public"}]'
		FROM generate_series(1, 5000) i JOIN (SELECT id, row_number() OVER () - 1 AS at FROM nodes WHERE organization_id = $1::uuid) n ON n.at = i % 20`, org, project)
	exec(`INSERT INTO sandbox_domains (hostname, organization_id, sandbox_id, port) SELECT name || '-' || $2 || '.example.com', organization_id, id, 8080 FROM sandboxes WHERE organization_id = $1::uuid`, org, stamp)
	exec(`ANALYZE sandboxes; ANALYZE sandbox_domains`)
	t.Cleanup(func() { exec(`DELETE FROM sandboxes WHERE organization_id = $1::uuid`, org) })
	id := one(`SELECT id::text FROM sandboxes WHERE organization_id = $1::uuid AND name = 's2500'`, org)
	node := one(`SELECT node_id::text FROM sandboxes WHERE id = $1::uuid`, id)
	nodes := []string{node}

	for _, c := range []struct {
		name string
		most time.Duration // About ten times what it takes.
		do   func() error
	}{
		{"a visit to a port", 20 * time.Millisecond, func() error { _, err := db.SandboxForPort(ctx, pools.admin, id); return err }},
		{"a visit to a name", 20 * time.Millisecond, func() error {
			_, _, err := db.SandboxOfDomain(ctx, pools.admin, "s2500-"+stamp+".example.com")
			return err
		}},
		{"one sandbox", 30 * time.Millisecond, func() error { _, err := db.GetSandbox(ctx, pools.app, org, id); return err }},
		{"the list of a node with 250", 300 * time.Millisecond, func() error { _, err := db.WantedSandboxes(ctx, pools.app, org, node); return err }},
		{"where a new one starts", 300 * time.Millisecond, func() error {
			_, err := db.SandboxPlace(ctx, pools.app, org, db.Sandbox{Isolation: "require-microvm", CPU: 1, MemoryMB: 256}, nodes)
			return err
		}},
		{"the ones that are out of time", 300 * time.Millisecond, func() error { _, err := db.GCExpiredSandboxes(ctx, pools.app, org); return err }},
		{"all of a project", 3 * time.Second, func() error { _, err := db.ListSandboxes(ctx, pools.app, org, project); return err }},
	} {
		best := time.Hour
		for range 5 {
			started := time.Now()
			if err := c.do(); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			best = min(best, time.Since(started))
		}
		t.Logf("%s: %s", c.name, best.Round(10*time.Microsecond))
		if best > c.most {
			t.Errorf("%s takes %s, and the limit is %s", c.name, best, c.most)
		}
	}
}
