package db_test

import (
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxSessions(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(what string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", what, err)
		}
	}
	stamp := time.Now().Format("150405.000000")
	org, owner := seedTenant(t, ctx, pools.admin, "Sessions", "sessions-"+stamp+"@example.com")
	other, _ := seedTenant(t, ctx, pools.admin, "Other", "other-sessions-"+stamp+"@example.com")
	boss := db.AuditActor{UserID: owner, Email: "boss@example.com"}
	insert := func(sql string, args ...any) (id string) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	project := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'lab') RETURNING id::text`, org)
	second := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'second') RETURNING id::text`, org)
	node := func(name string) string {
		return insert(`INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, cpu_cores, memory_total_mb, memory_free_mb, sandbox_tiers, sandbox_network, sandbox_sessions)
			VALUES ($1::uuid, $2, decode(md5(random()::text), 'hex'), 'online', NOW(), 4, 8192, 8192, '{container}', TRUE, TRUE) RETURNING id::text`, org, name)
	}
	nodes := []string{node("one"), node("two"), node("three")}
	create := func(name, session string, more func(*db.Sandbox)) (db.Sandbox, error) {
		t.Helper()
		want := db.Sandbox{ProjectID: project, Name: name, Isolation: db.SandboxAllowContainer, MemoryMB: 64, SessionID: session, TTLSeconds: db.MaxSandboxTTLSeconds}
		if more != nil {
			more(&want)
		}
		want, err := db.NormalizeSandbox(want)
		must(err)
		return db.CreateSandboxOnNode(ctx, pools.app, org, want, nil, nodes)
	}
	session, err := db.CreateSandboxSession(ctx, pools.app, org, db.SandboxSession{ProjectID: project, Name: "team", MaxSandboxes: 3, MaxMemoryMB: 200}, 600, boss)
	must(err)
	_, err = db.CreateSandboxSession(ctx, pools.app, org, db.SandboxSession{ProjectID: project, Name: "team"}, 0, boss)
	refused("the same name", err, "already has a session")
	_, err = db.CreateSandboxSession(ctx, pools.app, other, db.SandboxSession{ProjectID: project, Name: "theirs"}, 0, boss)
	refused("a project of another organization", err, "does not exist")
	_, err = db.CreateSandboxSession(ctx, pools.app, org, db.SandboxSession{ProjectID: project, Name: "many", MaxSandboxes: 21}, 0, boss)
	refused("too many", err, "between 1 and 20")

	first, err := create("The DB!", "team", nil)
	must(err)
	if first.SessionID != session.ID || first.SessionName != "the-db" || first.ExpiresAt.After(session.ExpiresAt.Add(2*time.Second)) {
		t.Errorf("the first one: %+v", first)
	}
	// The others go to its node, and not to the empty ones.
	web, err := create("web", session.ID, nil)
	must(err)
	if web.NodeID != first.NodeID {
		t.Errorf("in another node: %s and %s", first.NodeName, web.NodeName)
	}
	wanted, err := db.WantedSandboxes(ctx, pools.app, org, first.NodeID)
	must(err)
	if len(wanted) != 2 || wanted[0].Session != session.ID || wanted[0].SessionName != "the-db" || wanted[1].SessionName != "web" {
		t.Errorf("for the node: %+v", wanted)
	}
	_, err = create("the db", "team", nil)
	refused("the same address", err, "the-db.session")
	_, err = create("数据库", "team", nil)
	refused("without a letter", err, "needs a letter")
	_, err = create("large", "team", func(s *db.Sandbox) { s.MemoryMB = 128 })
	refused("the memory of all", err, "can have 200 MB")
	_, err = create("x", "team", func(s *db.Sandbox) { s.ProjectID = second })
	refused("from another project", err, "has no session")
	_, err = create("third", "team", nil)
	must(err)
	_, err = create("fourth", "team", nil)
	refused("one more", err, "has 3 sandboxes")

	// One time for all of them.
	longer, err := db.ExtendSandboxSession(ctx, pools.app, org, session.ID, 7200)
	must(err)
	if item, err := db.GetSandbox(ctx, pools.app, org, web.ID); err != nil || item.ExpiresAt.Sub(longer.ExpiresAt).Abs() > 2*time.Second || len(longer.Members) != 3 {
		t.Errorf("with more time: %v %+v %v", item.ExpiresAt, longer, err)
	}
	if item, err := db.ExtendSandbox(ctx, pools.app, org, web.ID, 86400); err != nil || item.ExpiresAt.After(longer.ExpiresAt) {
		t.Errorf("one lives longer than its session: %v %v", item.ExpiresAt, err)
	}
	// A volume for all of them, and for nobody else.
	volume := insert(`INSERT INTO sandbox_volumes (organization_id, project_id, name, node_id, tier, size_mb, state) VALUES ($1::uuid, $2::uuid, 'shared', $3::uuid, 'container', 64, 'ready') RETURNING id::text`, org, project, first.NodeID)
	shared, err := db.CreateSandboxSession(ctx, pools.app, org, db.SandboxSession{ProjectID: project, Name: "files"}, 600, boss)
	must(err)
	with := func(s *db.Sandbox) { s.Volumes = []db.SandboxMount{{Name: "shared", Path: "/data"}} }
	for _, name := range []string{"a", "b"} {
		item, err := create(name, shared.ID, with)
		must(err)
		if item.NodeID != first.NodeID || len(item.Volumes) != 1 {
			t.Errorf("with the volume: %+v", item)
		}
	}
	_, err = create("outside", "", with)
	refused("from outside of the session", err, "destroy that sandbox first")
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_volumes SET tier = 'microvm' WHERE id = $1::uuid`, volume)
	must(err)
	_, err = create("c", shared.ID, with)
	refused("two micro-VMs in one disk", err, "micro-VMs cannot share one")

	// A lost node does not take them apart.
	t.Setenv("NORIX_SANDBOX_NODE_LOSS_MINUTES", "1")
	_, err = pools.admin.Exec(ctx, `UPDATE nodes SET status = 'offline', last_seen_at = NOW() - INTERVAL '1 hour' WHERE id = $1::uuid`, first.NodeID)
	must(err)
	if moved, err := db.MoveLostSandboxes(ctx, pools.app, org, nodes[1:]); err != nil || len(moved) != 0 {
		t.Errorf("they moved: %+v %v", moved, err)
	}

	if all, err := db.ListSandboxSessions(ctx, pools.app, other, ""); err != nil || len(all) != 0 {
		t.Errorf("another organization: %+v %v", all, err)
	}
	_, err = db.EndSandboxSession(ctx, pools.app, other, session.ID, boss)
	refused("another organization", err, "does not exist")
	ended, err := db.EndSandboxSession(ctx, pools.app, org, session.ID, boss)
	must(err)
	if len(ended.Members) != 3 {
		t.Errorf("what it had: %+v", ended)
	}
	_, err = create("late", session.ID, nil)
	refused("after its end", err, "it ended")
	_, err = db.CreateSandboxSession(ctx, pools.app, org, db.SandboxSession{ProjectID: project, Name: "team"}, 0, boss)
	must(err)
}
