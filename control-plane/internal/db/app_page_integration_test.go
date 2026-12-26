package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestDeploymentsOfAnApplication(t *testing.T) {
	f := newAdoptFixture(t)
	list := func(org string) []db.AppDeployment {
		t.Helper()
		got, err := db.ListAppDeployments(f.ctx, f.app, org, f.workload)
		f.must(err)
		return got
	}
	if got := list(f.org); len(got) != 1 || !got[0].Live || got[0].Status != "running" {
		t.Fatalf("first: %+v", got)
	}

	f.deploy()
	f.deploy()
	got := list(f.org)
	if len(got) != 3 || got[0].Status != "deploying" || got[1].Status != "replaced" || got[0].Live || got[1].Live {
		t.Fatalf("while it deploys: %+v", got)
	}

	// The update fails, and the previous version still answers.
	f.exec(`UPDATE deployments SET status = 'failed' WHERE id = $1::uuid`, got[0].ID)
	f.exec(`UPDATE workload_replicas SET ready = TRUE, container_id = 'c1' WHERE workload_id = $1::uuid`, f.workload)
	if got := list(f.org); got[0].Live || got[0].Status != "failed" || !got[2].Live {
		t.Fatalf("after a failed update: %+v", got)
	}
	// Nothing answers when it is stopped.
	f.exec(`UPDATE workload_replicas SET ready = FALSE WHERE workload_id = $1::uuid`, f.workload)
	if got := list(f.org); got[2].Live {
		t.Fatalf("stopped: %+v", got)
	}

	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if got := list(other); len(got) != 0 {
		t.Fatalf("another organization sees %+v", got)
	}
	if _, err := db.ListAppDeployments(f.ctx, f.app, f.org, "nothing"); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateSavesTheRepository(t *testing.T) {
	f := newAdoptFixture(t)
	update := func(url, ref, file string) db.Workload {
		t.Helper()
		app, err := db.GetWorkload(f.ctx, f.app, f.org, f.workload)
		f.must(err)
		app.GitURL, app.GitRef, app.DockerfilePath = url, ref, file
		_, err = db.UpdateWorkload(f.ctx, f.app, f.org, app, db.AuditActor{})
		f.must(err)
		app, err = db.GetWorkload(f.ctx, f.app, f.org, f.workload)
		f.must(err)
		return app
	}
	if app := update("https://example.com/a.git", "main", "Dockerfile"); app.GitURL != "" {
		t.Fatalf("an application from an image got a repository: %q", app.GitURL)
	}
	f.exec(`UPDATE workloads SET source_kind = 'git' WHERE id = $1::uuid`, f.workload)
	if app := update("https://example.com/a.git", "next", "web/Dockerfile"); app.GitURL != "https://example.com/a.git" || app.GitRef != "next" || app.DockerfilePath != "web/Dockerfile" {
		t.Fatalf("not saved: %q %q %q", app.GitURL, app.GitRef, app.DockerfilePath)
	}
	if app := update("", "", ""); app.GitURL != "https://example.com/a.git" || app.GitRef != "next" {
		t.Fatalf("an empty value deleted it: %q %q", app.GitURL, app.GitRef)
	}
}
