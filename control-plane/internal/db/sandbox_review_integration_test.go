package db_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// What the review of 2026-12-31 found (#476).
func TestSandboxReview(t *testing.T) {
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
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pools.admin.Exec(ctx, query, args...)
		must(err)
	}
	stamp := time.Now().Format("150405.000000")
	tenant := func(name string) (org, project, node string) {
		org, _ = seedTenant(t, ctx, pools.admin, name, name+"-review-"+stamp+"@example.com")
		project = one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
		node = one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, cpu_cores, memory_total_mb, memory_free_mb, last_seen_at)
			VALUES ($1::uuid, 'one', decode(md5($2), 'hex'), 'online', TRUE, '{container}', TRUE, 4, 1000, 1000, NOW()) RETURNING id::text`, org, "review"+name+stamp)
		return org, project, node
	}
	org, project, node := tenant("first")
	other, otherProject, otherNode := tenant("second")
	create := func(org, project, node, name string, memory int32) db.Sandbox {
		t.Helper()
		wanted, err := db.NormalizeSandbox(db.Sandbox{ProjectID: project, Name: name, Template: "python", Isolation: "allow-container", MemoryMB: memory})
		must(err)
		made, err := db.CreateSandboxOnNode(ctx, pools.app, org, wanted, nil, []string{node})
		must(err)
		exec(`UPDATE sandboxes SET state = 'running' WHERE id = $1::uuid`, made.ID)
		return made
	}
	open := func(org string, item db.Sandbox, domain string) error {
		_, err := db.ChangeSandboxPorts(ctx, pools.app, org, item.ID, func([]db.SandboxPort) ([]db.SandboxPort, error) {
			if domain == "" {
				return []db.SandboxPort{}, nil
			}
			return []db.SandboxPort{{Port: 80, Access: "public", Domain: domain}}, nil
		})
		return err
	}

	t.Run("a node has room for one that starts again", func(t *testing.T) {
		first := create(org, project, node, "first", 700)
		exec(`UPDATE sandboxes SET state = 'stopped' WHERE id = $1::uuid`, first.ID)
		second := create(org, project, node, "second", 700)
		_, err := db.MoveSandbox(ctx, pools.app, org, first.ID, db.SandboxCreating)
		if err == nil || !strings.Contains(err.Error(), "no room") {
			t.Errorf("the memory of the node was promised twice: %v", err)
		}
		must(db.DestroySandbox(ctx, pools.app, org, second.ID))
		item, err := db.MoveSandbox(ctx, pools.app, org, first.ID, db.SandboxCreating)
		if err != nil || item.State != db.SandboxCreating {
			t.Errorf("with room: %+v %v", item, err)
		}
		must(db.DestroySandbox(ctx, pools.app, org, first.ID))
	})

	t.Run("a name stays with its organization", func(t *testing.T) {
		name := "demo-" + strings.ReplaceAll(stamp, ".", "-") + ".example.com"
		mine, theirs := create(org, project, node, "mine", 64), create(other, otherProject, otherNode, "theirs", 64)
		must(open(org, mine, name))
		must(db.DestroySandbox(ctx, pools.app, org, mine.ID))
		if _, _, err := db.SandboxOfDomain(ctx, pools.system, name); !errors.Is(err, db.ErrSandboxNotFound) {
			t.Errorf("something answers after the sandbox: %v", err)
		}
		if err := open(other, theirs, name); err == nil {
			t.Error("another organization got the name")
		}
		again := create(org, project, node, "again", 64)
		must(open(org, again, name))
		if id, _, err := db.SandboxOfDomain(ctx, pools.system, name); err != nil || id != again.ID {
			t.Errorf("another sandbox of the same organization: %s %v", id, err)
		}
		// Who closes the port gives the name back.
		must(open(org, again, ""))
		must(open(other, theirs, name))
		must(db.DestroySandbox(ctx, pools.app, other, theirs.ID))
		exec(`UPDATE sandbox_domains SET freed_at = NOW() - INTERVAL '31 days' WHERE hostname = $1`, name)
		_, err := db.GCExpiredSandboxes(ctx, pools.app, other)
		must(err)
		must(open(org, again, name))
		must(open(org, again, ""))

		app := "app-" + name
		environment := one(`INSERT INTO environments (organization_id, project_id, name, slug) VALUES ($1::uuid, $2::uuid, 'production', 'production') RETURNING id::text`, other, otherProject)
		workload := one(`INSERT INTO workloads (organization_id, project_id, environment_id, name, runtime, image_or_source) VALUES ($1::uuid, $2::uuid, $3::uuid, 'web', 'container', 'nginx') RETURNING id::text`, other, otherProject, environment)
		exec(`INSERT INTO domain_routes (organization_id, workload_id, hostname, status, tls_mode, edge_generation) VALUES ($1::uuid, $2::uuid, $3, 'pending', 'internal', 1)`, other, workload, app)
		if err := open(org, again, app); err == nil {
			t.Error("a sandbox got the domain of an app of another organization")
		}
		must(db.DestroySandbox(ctx, pools.app, org, again.ID))
	})

	t.Run("an app does not take the name of a port", func(t *testing.T) {
		name := "port." + strings.ReplaceAll(stamp, ".", "-") + ".example.com"
		parent := name[len("port."):]
		app := func(org, project string) string {
			environment := one(`INSERT INTO environments (organization_id, project_id, name, slug) VALUES ($1::uuid, $2::uuid, 'apps', 'apps') RETURNING id::text`, org, project)
			return one(`INSERT INTO workloads (organization_id, project_id, environment_id, name, runtime, image_or_source) VALUES ($1::uuid, $2::uuid, $3::uuid, 'shop', 'container', 'nginx') RETURNING id::text`, org, project, environment)
		}
		shop, stranger := app(org, project), app(other, otherProject)
		assign := func(org, workload, name string) (db.DomainRoute, error) {
			return db.AssignDomain(ctx, pools.app, org, workload, name, "", db.AuditActor{})
		}
		refused := func(what, says string, err error) {
			t.Helper()
			var problem db.DomainProblem
			if !errors.As(err, &problem) || !strings.Contains(err.Error(), says) {
				t.Errorf("%s: %v", what, err)
			}
		}
		box := create(org, project, node, "box", 64)
		must(open(org, box, name))
		for _, taken := range []string{name, "*." + parent} {
			_, err := assign(org, shop, taken)
			refused(taken, `of the sandbox "box"`, err)
			_, err = assign(other, stranger, taken)
			refused(taken+" in another organization", "another organization", err)
			if err != nil && strings.Contains(err.Error(), `"box"`) {
				t.Error("another organization sees the name of the sandbox")
			}
		}
		_, err := assign(org, shop, "*.port."+parent)
		must(err)

		must(db.DestroySandbox(ctx, pools.app, org, box.ID))
		_, err = assign(other, stranger, name)
		refused("a name that waits for its organization", "another organization", err)
		route, err := assign(org, shop, name)
		must(err)
		again := create(org, project, node, "box2", 64)
		if err := open(org, again, name); err == nil || !strings.Contains(err.Error(), `the app "shop"`) {
			t.Errorf("a port with the name of an app: %v", err)
		}
		must(db.UnassignDomain(ctx, pools.app, org, route.ID, db.AuditActor{}))
		exec(`DELETE FROM domain_routes WHERE id = $1::uuid`, route.ID)

		// One of before the update stays.
		exec(`INSERT INTO domain_routes (organization_id, workload_id, hostname, status, tls_mode, edge_generation) VALUES ($1::uuid, $2::uuid, $3, 'active', 'internal', 1)`, org, shop, "old."+parent)
		exec(`INSERT INTO sandbox_domains (hostname, organization_id, sandbox_id, port) VALUES ($1, $2::uuid, $3::uuid, 90)`, "old."+parent, org, again.ID)
		if _, err := assign(org, shop, "old."+parent); err != nil {
			t.Errorf("one that the app had: %v", err)
		}
		exec(`DELETE FROM sandbox_domains WHERE hostname = $1`, "old."+parent)

		// The names of a Compose app are other ones.
		stack, err := db.CreateComposeStack(ctx, pools.app, org, db.CreateComposeStackInput{ProjectID: project, EnvironmentID: one(`SELECT id::text FROM environments WHERE project_id = $1::uuid LIMIT 1`, project), Name: "todo", GitURL: "https://git.example.com/a.git", GitRef: "main", ComposePath: "compose.yml", Domains: map[string]string{"web": "stack." + parent}}, db.AuditActor{})
		must(err)
		if err := open(org, again, "stack."+parent); err == nil || !strings.Contains(err.Error(), `the app "todo"`) {
			t.Errorf("a port with the name of a Compose app: %v", err)
		}
		must(open(org, again, "taken."+parent))
		save := func(name string) error {
			_, err := db.UpdateComposeStackSpec(ctx, pools.app, org, stack.ID, nil, map[string]string{"web": name}, nil, db.AuditActor{})
			return err
		}
		refused("a Compose app with the name of a port", `of the sandbox "box2"`, save("taken."+parent))
		must(save("stack." + parent))

		for i := range 20 {
			race := fmt.Sprintf("race%d.%s", i, parent)
			var both sync.WaitGroup
			var inApp, inPort error
			both.Go(func() { _, inApp = assign(org, shop, race) })
			both.Go(func() { inPort = open(org, again, race) })
			both.Wait()
			if (inApp == nil) == (inPort == nil) {
				t.Fatalf("both at once: %v, %v", inApp, inPort)
			}
		}
		must(db.DestroySandbox(ctx, pools.app, org, again.ID))
	})

	t.Run("many that ask for ready ones do not stop the panel", func(t *testing.T) {
		like, err := db.NormalizeSandbox(db.Sandbox{ProjectID: project, Name: "x", Template: "python", Isolation: "allow-container", MemoryMB: 64})
		must(err)
		must(db.SetSandboxPool(ctx, pools.app, org, like, "python", 2))
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var all sync.WaitGroup
		for range 40 {
			all.Go(func() {
				if _, err := db.FillSandboxPools(ctx, pools.app, org, []string{node}); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
		if got := one(`SELECT COUNT(*)::text FROM sandboxes WHERE organization_id = $1::uuid AND prepared_for IS NOT NULL AND state = 'creating'`, org); got != "2" {
			t.Errorf("%s ready ones, and the pool is of 2", got)
		}
		must(db.SetSandboxPool(ctx, pools.app, org, like, "python", 0))
	})

	t.Run("the copy of a template stays while it goes outside", func(t *testing.T) {
		template := one(`INSERT INTO sandbox_templates (organization_id, project_id, name, version, base) VALUES ($1::uuid, $2::uuid, 'tools', 1, 'python') RETURNING id::text`, org, project)
		build := create(org, project, node, "build", 64)
		exec(`UPDATE sandboxes SET prepared_for = $2::uuid WHERE id = $1::uuid`, build.ID, template)
		exec(`INSERT INTO sandbox_snapshots (organization_id, project_id, name, sandbox_id, node_id, memory, internal, tier, template, cpu, memory_mb, disk_mb, env_vars, expires_at, state, created_at)
			VALUES ($1::uuid, $2::uuid, 'template tools@1', $3::uuid, $4::uuid, FALSE, TRUE, 'container', 'python', 1, 64, 64, '{}', NOW() + INTERVAL '1 day', 'ready', NOW() - INTERVAL '31 minutes')`, org, project, build.ID, node)
		count := func() string {
			_, err := db.EndOldSnapshots(ctx, pools.app, org)
			must(err)
			return one(`SELECT COUNT(*)::text FROM sandbox_snapshots WHERE sandbox_id = $1::uuid`, build.ID)
		}
		if got := count(); got != "1" {
			t.Error("the copy of a build that goes on was deleted")
		}
		exec(`UPDATE sandbox_templates SET state = 'failed' WHERE id = $1::uuid`, template)
		if got := count(); got != "0" {
			t.Error("the copy of a build that ended stays")
		}
	})

	t.Run("the ones that ended long ago are forgotten", func(t *testing.T) {
		exec(`INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, state, tier, updated_at)
			SELECT $1::uuid, $2::uuid, 'old-' || n, 'python', 60, 1, 64, 'deny', NOW(), 'deleted', 'container', NOW() - CASE WHEN n <= 50 THEN INTERVAL '40 days' ELSE INTERVAL '1 day' END FROM generate_series(1, 350) n`, other, otherProject)
		_, err := db.GCExpiredSandboxes(ctx, pools.app, other)
		must(err)
		if got := one(`SELECT COUNT(*)::text FROM sandboxes WHERE organization_id = $1::uuid AND name LIKE 'old-%'`, other); got != "300" {
			t.Errorf("%s are left, and not 300", got)
		}
		alive := create(other, otherProject, otherNode, "alive", 64)
		list, err := db.ListSandboxes(ctx, pools.app, other, "")
		must(err)
		if len(list) != 201 || list[0].ID != alive.ID {
			t.Errorf("the list has %d", len(list))
		}
	})
}

func TestTheAddressesOfThePanelAreReserved(t *testing.T) {
	for name, value := range map[string]string{
		"NORIX_PUBLIC_URL": "https://Panel.example.com", "NORIX_PANEL_DOMAIN": "panel.example.com", "NORIX_PANEL_ADDRESS": "http://panel.example.com:8080",
		"NORIX_WEB_ORIGIN": "https://panel.example.com", "CORS_ALLOWED_ORIGINS": "https://a.example.com, https://panel.example.com",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if db.CheckSandboxDomain("panel.example.com") == nil {
				t.Error("a sandbox can have the address of the panel")
			}
			f := newAdoptFixture(t)
			var refused db.DomainProblem
			if _, err := db.AssignDomain(f.ctx, f.app, f.org, f.workload, "panel.example.com", "", db.AuditActor{}); !errors.As(err, &refused) {
				t.Errorf("an app can have the address of the panel: %v", err)
			}
			if err := db.CheckSandboxDomain("demo.example.com"); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestAPolicyWithoutAddressesIsNotOpen(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	org, owner := seedTenant(t, ctx, pools.admin, "Wide", fmt.Sprintf("wide-%d@example.com", time.Now().UnixNano()))
	who := db.AuditActor{UserID: owner, Email: "wide@example.com"}
	if _, err := db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{EgressMode: "restricted"}, false, who); err != nil {
		t.Fatal(err)
	}
	for address, good := range map[string]bool{"0.0.0.0/0": false, "0.0.0.0/0:443": false, "128.0.0.0/1": false, "203.0.113.0/24": true, "example.com:443": true} {
		err := db.CheckSandboxPolicy(ctx, pools.app, org, db.SandboxAsk{Template: "python", EgressMode: "restricted", EgressAllow: []string{address}}, who)
		if (err == nil) != good {
			t.Errorf("%s: %v", address, err)
		}
	}
}
