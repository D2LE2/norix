package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) home() db.Home {
	f.t.Helper()
	home, err := db.GetHome(f.ctx, f.app, f.org)
	f.must(err)
	return home
}

func (f *adoptFixture) attention(kinds ...string) []db.HomeAttention {
	f.t.Helper()
	got := f.home().Attention
	if len(got) != len(kinds) {
		f.t.Fatalf("want %v, got %+v", kinds, got)
	}
	for i, kind := range kinds {
		if got[i].Kind != kind {
			f.t.Fatalf("want %v, got %+v", kinds, got)
		}
	}
	return got
}

func TestHomeCountsAndSaysWhatNeedsAttention(t *testing.T) {
	f := newAdoptFixture(t)
	home := f.home()
	if len(home.Projects) != 1 || home.Projects[0] != (db.HomeProject{ID: home.Projects[0].ID, Name: "adopt", Environments: 1, Resources: 1, Running: 1}) {
		t.Fatalf("projects: %+v", home.Projects)
	}
	if len(home.Deployments) != 1 || home.Deployments[0].Name != "web" || home.Deployments[0].Status != "running" {
		t.Fatalf("deployments: %+v", home.Deployments)
	}
	f.attention()

	f.deploy()
	if p := f.home().Projects[0]; p.Busy != 1 || p.Running != 0 {
		t.Fatalf("while it deploys: %+v", p)
	}
	f.deploy()
	if got := f.home().Deployments; len(got) != 3 || got[0].Status != "deploying" || got[1].Status != "replaced" || got[2].Status != "running" {
		t.Fatalf("deployments: %+v", got)
	}
	f.report("failed", "c1", f.row().Generation)
	if p := f.home().Projects[0]; p.Failing != 1 {
		t.Fatalf("after a failure: %+v", p)
	}
	if app := f.attention("app")[0]; app.ID != f.workload || app.ProjectID == "" {
		t.Fatalf("attention: %+v", app)
	}

	domain := f.domain()
	f.exec(`UPDATE domain_routes SET status = 'failed', last_error = 'no proxy' WHERE id = $1::uuid`, domain)
	if got := f.attention("app", "domain"); got[1].Detail != "no proxy" || got[1].Name != "app.localhost" {
		t.Fatalf("domain: %+v", got[1])
	}
	f.exec(`INSERT INTO backups (organization_id, filename, status, message) VALUES ($1::uuid, 'a', 'failed', 'disk full')`, f.org)
	f.setNode(f.node, "offline")
	f.attention("node", "app", "domain", "panel_backup")
	f.exec(`INSERT INTO backups (organization_id, filename, status, created_at) VALUES ($1::uuid, 'b', 'completed', NOW() + INTERVAL '1 second')`, f.org)
	f.attention("node", "app", "domain")

	// A Compose file is a resource of its project.
	f.exec(`INSERT INTO compose_stacks (organization_id, project_id, environment_id, name, git_url, assigned_node_id, status, message)
		SELECT organization_id, project_id, environment_id, 'todo', 'https://example.com/a.git', $2::uuid, 'degraded', 'db stopped' FROM workloads WHERE id = $1::uuid`, f.workload, f.node)
	if p := f.home().Projects[0]; p.Resources != 2 || p.Failing != 2 {
		t.Fatalf("with a Compose file: %+v", p)
	}
	found := false
	for _, item := range f.home().Attention {
		found = found || item.Kind == "compose_part" && item.Name == "todo" && item.Detail == "db stopped"
	}
	if !found {
		t.Fatalf("attention: %+v", f.home().Attention)
	}

	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	empty, err := db.GetHome(f.ctx, f.app, other)
	f.must(err)
	if len(empty.Projects)+len(empty.Attention)+len(empty.Deployments) != 0 {
		t.Fatalf("another organization sees %+v", empty)
	}
}
