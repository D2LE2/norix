package db_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Each environment has its own names, databases and network (#616).
func TestEnvironmentsAreSeparate(t *testing.T) {
	f := newAdoptFixture(t)
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	project := f.home().Projects[0].ID
	hex := func(id string) string { return strings.ReplaceAll(id, "-", "") }
	app := func(environment string) (db.Workload, error) {
		return db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
			ProjectID: project, EnvironmentID: environment, Name: "shop", ImageOrSource: "nginx:1", Runtime: "container",
			MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1,
		}, db.AuditActor{})
	}
	database := func(environment string) (db.ManagedDatabase, error) {
		return db.CreateManagedDatabase(f.ctx, f.app, f.org, project, environment, "postgres", "data", "")
	}
	staging, err := db.CreateEnvironment(f.ctx, f.app, f.org, project, "Staging", "", db.AuditActor{})
	f.must(err)

	apps, networks := map[string]string{}, map[string]string{
		"": "", staging.ID: "norix-p-" + hex(project) + "-" + hex(staging.ID)[:12],
	}
	for environment := range networks {
		created, err := app(environment)
		f.must(err)
		apps[created.ID] = networks[environment]
		if _, err := app(environment); err == nil || !strings.Contains(err.Error(), "_name_key") {
			t.Fatalf("a repeated app: %v", err)
		}
		_, err = database(environment)
		f.must(err)
		if _, err := database(environment); err == nil || !strings.Contains(err.Error(), "_name_key") {
			t.Fatalf("a repeated database: %v", err)
		}
		_, _, err = db.DeployWorkloadReplicas(f.ctx, f.app, f.org, created.ID, 80, db.AuditActor{})
		f.must(err)
	}

	for _, item := range f.plan(f.node) {
		if want, ok := apps[item.WorkloadID]; ok && item.NetworkName != want {
			t.Errorf("app in %q, want %q", item.NetworkName, want)
		}
	}
	databases, err := db.ListManagedDatabases(f.ctx, f.app, f.org, project)
	f.must(err)
	environmentOf := map[string]string{}
	for _, item := range databases {
		environmentOf[item.ID] = item.EnvironmentID
	}
	plan, err := db.ListDesiredManagedDatabasesForNode(f.ctx, f.app, f.org, f.node)
	f.must(err)
	if len(plan) != 2 {
		t.Fatalf("databases: %+v", plan)
	}
	for _, item := range plan {
		want := ""
		if environmentOf[item.ID] == staging.ID {
			want = networks[staging.ID]
		}
		if item.NetworkName != want {
			t.Errorf("database in %q, want %q", item.NetworkName, want)
		}
	}

	// The internal names do not collide either.
	_, err = db.GetDesiredNetworkPlan(f.ctx, f.app, f.org, f.node)
	f.must(err)
	records, err := db.ListDNSRecords(f.ctx, f.app, f.org)
	f.must(err)
	var names []string
	for _, record := range records {
		names = append(names, record.Name)
	}
	for _, want := range []string{"shop.adopt.norix.internal", "shop.staging.adopt.norix.internal"} {
		if !strings.Contains(strings.Join(names, " ")+" ", want+" ") {
			t.Errorf("no %s in %v", want, names)
		}
	}

	// A database keeps its environment alive.
	f.exec(`DELETE FROM workloads WHERE environment_id = $1::uuid`, staging.ID)
	if err := db.DeleteEnvironment(f.ctx, f.app, f.org, staging.ID, db.AuditActor{}); !errors.Is(err, db.ErrEnvironmentInUse) {
		t.Fatalf("deleted with a database: %v", err)
	}

	// An environment from before #616 shares the network, so a name of Production is taken there.
	old, err := db.CreateEnvironment(f.ctx, f.app, f.org, project, "Old", "", db.AuditActor{})
	f.must(err)
	f.exec(`UPDATE environments SET isolated = FALSE WHERE id = $1::uuid`, old.ID)
	if _, err := app(old.ID); !errors.Is(err, db.ErrEnvironmentInvalid) {
		t.Fatalf("the same name in a shared network: %v", err)
	}
}
