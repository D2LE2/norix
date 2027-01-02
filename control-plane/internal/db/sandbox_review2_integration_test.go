package db_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The findings of #794.
func TestSandboxReviewOfTheRest(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	one := func(query string, args ...any) (text string) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, query, args...).Scan(&text))
		return text
	}
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := pools.admin.Exec(ctx, query, args...)
		must(err)
	}
	stamp := fmt.Sprint(time.Now().UnixNano())
	org, user := seedTenant(t, ctx, pools.admin, "Rest", "rest-"+stamp+"@example.com")
	who := db.AuditActor{UserID: user, Email: "rest@example.com"}
	newProject := func(name string) string {
		return one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, $2) RETURNING id::text`, org, name)
	}
	newNode := func(name string) string {
		return one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, cpu_cores, memory_total_mb, memory_free_mb, last_seen_at)
			VALUES ($1::uuid, $2, decode(md5($2 || $3), 'hex'), 'online', TRUE, '{container}', TRUE, 4, 4000, 4000, NOW()) RETURNING id::text`, org, name, stamp)
	}
	project, node := newProject("shop"), newNode("first")
	create := func(name, template string) db.Sandbox {
		t.Helper()
		wanted, err := db.NormalizeSandbox(db.Sandbox{ProjectID: project, Name: name, Template: template, Isolation: "allow-container", MemoryMB: 64})
		must(err)
		made, err := db.CreateSandboxOnNode(ctx, pools.app, org, wanted, map[string]string{"KEY": "value"}, []string{node})
		must(err)
		exec(`UPDATE sandboxes SET state = 'running' WHERE id = $1::uuid`, made.ID)
		return made
	}

	t.Run("a project with something of its sandboxes stays", func(t *testing.T) {
		for name, add := range map[string]string{
			"1 sandbox(es)": `INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, state, tier) VALUES ($1::uuid, $2::uuid, 'a', 'python', 60, 1, 64, 'deny', NOW() + INTERVAL '1 hour', 'stopped', 'container')`,
			"1 volume(s)":   `INSERT INTO sandbox_volumes (organization_id, project_id, name, node_id, tier, size_mb) SELECT $1::uuid, $2::uuid, 'data', id, 'container', 64 FROM nodes WHERE organization_id = $1::uuid LIMIT 1`,
			"1 copies":      `INSERT INTO sandbox_templates (organization_id, project_id, name, version, base) VALUES ($1::uuid, $2::uuid, 'tools', 1, 'python')`,
		} {
			other := newProject(name)
			exec(add, org, other)
			if err := db.DeleteProject(ctx, pools.app, org, other, who); !errors.Is(err, db.ErrProjectNotEmpty) || !strings.Contains(err.Error(), name) {
				t.Errorf("with %s: %v", name, err)
			}
		}
		empty := newProject("empty")
		exec(`INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, state, tier) VALUES ($1::uuid, $2::uuid, 'a', 'python', 60, 1, 64, 'deny', NOW(), 'deleted', 'container')`, org, empty)
		must(db.DeleteProject(ctx, pools.app, org, empty, who))
	})

	t.Run("a sandbox does not start from an image", func(t *testing.T) {
		if _, err := db.FindSandboxTemplate(ctx, pools.app, org, project, "image:norix/shop:1"); err == nil {
			t.Error("it can start from any image that the node has")
		}
		made, err := db.AddSandboxTemplate(ctx, pools.app, org, db.SandboxTemplate{ProjectID: project, Name: "from-image", Base: "image:debian:12"})
		must(err)
		must(db.EndSandboxTemplate(ctx, pools.app, org, made.ID, "", "no"))
	})

	t.Run("the build of an image asks its registry", func(t *testing.T) {
		item := create("from-registry", "python")
		exec(`UPDATE sandboxes SET template = 'image:debian:12' WHERE id = $1::uuid`, item.ID)
		wanted, err := db.WantedSandboxes(ctx, pools.app, org, node)
		must(err)
		for _, it := range wanted {
			if it.Pull != (it.ID == item.ID) {
				t.Errorf("%s: pull %v", it.Image, it.Pull)
			}
		}
		must(db.DestroySandbox(ctx, pools.app, org, item.ID))
	})

	t.Run("an owner sees all of what is asked", func(t *testing.T) {
		_, err := db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{ProjectID: project, EgressMode: "deny", Approvals: true}, false, who)
		must(err)
		ask := db.SandboxAsk{ProjectID: project, Template: "python", EgressMode: "restricted"}
		for i := range 100 {
			ask.EgressAllow = append(ask.EgressAllow, fmt.Sprintf("a-long-name-of-a-server-%03d.example.com:443", i))
		}
		if db.CheckSandboxPolicy(ctx, pools.app, org, ask, who) == nil {
			t.Fatal("the rule does not work")
		}
		found, err := db.ListSandboxApprovals(ctx, pools.app, org)
		must(err)
		if len(found) != 1 || !strings.Contains(found[0].Wants, ask.EgressAllow[99]) {
			t.Errorf("the last address is not there: %+v", found)
		}
		_, err = db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{ProjectID: project}, false, who)
		must(err)
	})

	t.Run("one that waits is of nobody", func(t *testing.T) {
		like, err := db.NormalizeSandbox(db.Sandbox{ProjectID: project, Name: "x", Template: "node", Isolation: "allow-container", MemoryMB: 64})
		must(err)
		must(db.SetSandboxPool(ctx, pools.app, org, like, "node", 1))
		_, err = db.FillSandboxPools(ctx, pools.app, org, []string{node})
		must(err)
		waits := one(`UPDATE sandboxes SET state = 'running', ports = '[{"port": 80, "access": "public"}]' WHERE organization_id = $1::uuid AND prepared_for IS NOT NULL RETURNING id::text`, org)
		if _, err := db.GetSandbox(ctx, pools.app, org, waits); !errors.Is(err, db.ErrSandboxNotFound) {
			t.Errorf("somebody can use it: %v", err)
		}
		if given := create("given", "node"); given.ID != waits || len(given.Ports) != 0 {
			t.Errorf("it came with something of before: %+v", given)
		}
		must(db.SetSandboxPool(ctx, pools.app, org, like, "node", 0))
	})

	t.Run("the good versions stay", func(t *testing.T) {
		build := func(good bool) {
			t.Helper()
			made, err := db.AddSandboxTemplate(ctx, pools.app, org, db.SandboxTemplate{ProjectID: project, Name: "app", Base: "python"})
			must(err)
			if !good {
				must(db.EndSandboxTemplate(ctx, pools.app, org, made.ID, "", "it failed"))
				return
			}
			copied := one(`INSERT INTO sandbox_snapshots (organization_id, project_id, name, node_id, memory, internal, tier, template, cpu, memory_mb, disk_mb, env_vars, expires_at, state)
				VALUES ($1::uuid, $2::uuid, $3, $4::uuid, FALSE, TRUE, 'container', 'python', 1, 64, 64, '{}', NOW() + INTERVAL '1 day', 'ready') RETURNING id::text`, org, project, made.ID, node)
			must(db.EndSandboxTemplate(ctx, pools.app, org, made.ID, copied, ""))
		}
		versions := func() string {
			return one(`SELECT string_agg(version::text, ' ' ORDER BY version) FROM sandbox_templates WHERE project_id = $1::uuid AND name = 'app'`, project)
		}
		for _, good := range []bool{true, false, false, true} {
			build(good)
		}
		if got := versions(); got != "1 4" {
			t.Errorf("after two that failed: %s", got)
		}
		build(true)
		build(true)
		if got := versions(); got != "4 5 6" {
			t.Errorf("the last three: %s", got)
		}
	})

	t.Run("a node cannot fill the events", func(t *testing.T) {
		item := create("loud", "python")
		use := db.SandboxUse{}
		for range 500 {
			use.Signals = append(use.Signals, db.SandboxSignal{ID: item.ID, Kind: "scan", Detail: "a\x00b"}, db.SandboxSignal{ID: item.ID, Kind: "invented", Detail: "x"})
		}
		_, err := db.SaveSandboxUse(ctx, pools.app, org, node, use)
		must(err)
		if got := one(`SELECT COUNT(*)::text FROM sandbox_events WHERE sandbox_id = $1::uuid AND kind = 'signal'`, item.ID); got != "1" {
			t.Errorf("%s events", got)
		}
	})

	t.Run("a secret that does not open leaves the others", func(t *testing.T) {
		item := create("closed", "python")
		exec(`UPDATE sandboxes SET secrets = '{"KEY": "broken"}' WHERE id = $1::uuid`, item.ID)
		wanted, err := db.WantedSandboxes(ctx, pools.app, org, node)
		if err != nil || len(wanted) < 2 {
			t.Errorf("the node has no list: %d %v", len(wanted), err)
		}
	})

	t.Run("a lost node", func(t *testing.T) {
		t.Setenv("NORIX_SANDBOX_NODE_LOSS_MINUTES", "1")
		plain, agent, gone := create("plain", "python"), create("agent", "python"), create("gone", "python")
		exec(`UPDATE sandboxes SET template = 'agent:freehand' WHERE id = $1::uuid`, agent.ID)
		exec(`UPDATE sandboxes SET template = 'app@1' WHERE id = $1::uuid`, gone.ID)
		with := create("with-copy", "python")
		copied := one(`SELECT snapshot_id::text FROM sandbox_templates WHERE project_id = $1::uuid AND name = 'app' AND version = 6`, project)
		exec(`UPDATE sandboxes SET template = 'app@6', snapshot_id = $2::uuid, disk_mb = 64 WHERE id = $1::uuid`, with.ID, copied)
		second := newNode("second")
		exec(`UPDATE nodes SET status = 'offline', last_seen_at = NOW() - INTERVAL '10 minutes' WHERE id = $1::uuid`, node)
		where := func(item db.Sandbox) string {
			return one(`SELECT n.name || ' ' || COALESCE(s.snapshot_id::text, '') FROM sandboxes s JOIN nodes n ON n.id = s.node_id WHERE s.id = $1::uuid`, item.ID)
		}
		_, err := db.MoveLostSandboxes(ctx, pools.app, org, []string{second})
		must(err)
		if where(plain) != "second " || where(agent) != "first " || where(gone) != "first " || where(with) != "first "+copied {
			t.Errorf("without the copy: %s, %s, %s, %s", where(plain), where(agent), where(gone), where(with))
		}
		// Two asked for the same copy, and the one that failed took the row away.
		must(db.EndSandboxFetch(ctx, pools.app, org, copied, second, false))
		must(db.EndSandboxFetch(ctx, pools.app, org, copied, second, true))
		_, err = db.MoveLostSandboxes(ctx, pools.app, org, []string{second})
		must(err)
		if where(with) != "second "+copied {
			t.Errorf("with the copy in the other node: %s", where(with))
		}
	})
}

func TestSandboxOpensLess(t *testing.T) {
	is := func(mode string, allow ...string) db.Sandbox { return db.Sandbox{EgressMode: mode, EgressAllow: allow} }
	for _, c := range []struct {
		before, after db.Sandbox
		less          bool
	}{
		{is("open"), is("deny"), true},
		{is("open"), is("restricted", "a.test"), true},
		{is("restricted", "*.a.test", "10.0.0.0/8"), is("restricted", "b.a.test:443", "10.1.0.0/16"), true},
		{is("restricted", "a.test"), is("restricted", "a.test", "b.test"), false},
		{is("restricted", "a.test:443"), is("restricted", "a.test"), false},
		{is("restricted", "a.test"), is("open"), false},
		{is("deny"), is("restricted", "a.test"), false},
	} {
		if got := db.SandboxOpensLess(c.before, c.after); got != c.less {
			t.Errorf("from %s %v to %s %v: %v", c.before.EgressMode, c.before.EgressAllow, c.after.EgressMode, c.after.EgressAllow, got)
		}
	}
}
