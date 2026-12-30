package db_test

import (
	"errors"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestProjectPageHasEveryResource(t *testing.T) {
	f := newAdoptFixture(t)
	project := f.home().Projects[0].ID
	f.exec(`INSERT INTO managed_databases (organization_id, project_id, environment_id, engine, name, status, node_id, container_id)
		VALUES ($1::uuid, $2::uuid, (SELECT id FROM environments WHERE project_id = $2::uuid), 'postgres', 'orders', 'ready', $3::uuid, 'c9')`, f.org, project, f.node)
	f.exec(`INSERT INTO compose_stacks (organization_id, project_id, environment_id, name, git_url, domains)
		SELECT $1::uuid, $2::uuid, id, 'todo', 'https://example.com/a.git', '{"web":"todo.example.com"}' FROM environments WHERE project_id = $2::uuid`, f.org, project)

	page, err := db.GetProjectPage(f.ctx, f.app, f.org, project)
	f.must(err)
	if page.Name != "adopt" || len(page.Environments) != 1 || len(page.Resources) != 3 {
		t.Fatalf("page: %+v", page)
	}
	database, compose, app := page.Resources[0], page.Resources[1], page.Resources[2]
	if database.Kind != "database" || database.Source != "postgres" || database.EnvironmentID != page.Environments[0].ID || database.Nodes == "" {
		t.Fatalf("database: %+v", database)
	}
	if compose.Kind != "compose" || compose.Domain != "todo.example.com" || compose.EnvironmentID != page.Environments[0].ID || compose.Nodes != "" {
		t.Fatalf("compose: %+v", compose)
	}
	if app.Kind != "app" || app.ID != f.workload || app.EnvironmentID != page.Environments[0].ID || app.Nodes != database.Nodes || app.Domain != "" {
		t.Fatalf("app: %+v", app)
	}

	// A domain is an address only when it works.
	domain := f.domain()
	f.edge(domain, "active")
	page, err = db.GetProjectPage(f.ctx, f.app, f.org, project)
	f.must(err)
	if got := page.Resources[2].Domain; got != "app.localhost" {
		t.Fatalf("domain: %q", got)
	}

	other, _ := seedTenant(t, f.ctx, f.admin, "Other project page", "other-project-page@norix.test")
	for _, id := range []string{project, "nothing"} {
		if _, err := db.GetProjectPage(f.ctx, f.app, other, id); !errors.Is(err, db.ErrProjectNotFound) {
			t.Fatalf("another organization, %s: %v", id, err)
		}
	}
}
