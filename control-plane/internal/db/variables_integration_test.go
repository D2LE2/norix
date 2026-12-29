package db_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

const (
	keyA = "abababababababababababababababababababababababababababababababab"
	keyB = "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"
)

type scopes struct{ project, environment, team string }

func (f *adoptFixture) scopes() (s scopes) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text, environment_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&s.project, &s.environment))
	team, err := db.CreateTeam(f.ctx, f.app, f.org, "Web", "web")
	f.must(err)
	s.team = team.ID
	f.exec(`UPDATE projects SET team_id = $2::uuid WHERE id = $1::uuid`, s.project, s.team)
	return s
}

func (f *adoptFixture) env() map[string]string {
	f.t.Helper()
	w, err := db.GetWorkload(f.ctx, f.app, f.org, f.workload)
	f.must(err)
	return w.Environment
}

// Each level wins over the one before it, with the real queries (#353).
func TestVariablesOfEachLevel(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f := newAdoptFixture(t)
	s := f.scopes()
	want := func(value string) {
		t.Helper()
		if got := f.env()["LEVEL"]; got != value {
			t.Fatalf("LEVEL = %q, want %q", got, value)
		}
	}
	save := func(entry db.SharedVariableEntry, err error) db.SharedVariableEntry {
		t.Helper()
		f.must(err)
		return entry
	}
	save(db.UpsertOrganizationSharedVariable(f.ctx, f.app, f.org, "LEVEL", "organization", true))
	save(db.UpsertOrganizationSharedVariable(f.ctx, f.app, f.org, "ONLY_ORG", "yes", false))
	want("organization")
	save(db.UpsertTeamSharedVariable(f.ctx, f.app, f.org, s.team, "LEVEL", "team", true))
	want("team")
	save(db.UpsertProjectSharedVariable(f.ctx, f.app, f.org, s.project, "LEVEL", "project", true))
	want("project")
	save(db.UpsertEnvironmentSharedVariable(f.ctx, f.app, f.org, s.project, s.environment, "LEVEL", "environment", true))
	want("environment")
	save(db.UpsertApplicationSharedVariable(f.ctx, f.app, f.org, f.workload, "LEVEL", "app store", true))
	want("app store")

	var orgStore string
	f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM variable_stores WHERE organization_id = $1::uuid AND scope_type = 'organization'`, f.org).Scan(&orgStore))
	_, err := db.UpsertWorkloadVariableRef(f.ctx, f.app, f.org, f.workload, orgStore, "LEVEL", "")
	f.must(err)
	want("organization") // a reference wins over the levels
	_, err = db.UpsertWorkloadVariableRef(f.ctx, f.app, f.org, f.workload, orgStore, "LEVEL", "OTHER_NAME")
	f.must(err)
	want("app store")
	if got := f.env()["OTHER_NAME"]; got != "organization" {
		t.Fatalf("OTHER_NAME = %q", got)
	}
	f.must(db.SetWorkloadEnvironment(f.ctx, f.app, f.org, f.workload, map[string]string{"LEVEL": "app"}))
	want("app")

	// The node receives the same ones.
	got := f.desired().Environment
	if got["LEVEL"] != "app" || got["ONLY_ORG"] != "yes" || got["OTHER_NAME"] != "organization" {
		t.Fatalf("the node receives %v", got)
	}

	// Nothing of this is readable in the database.
	var readable int
	f.must(f.admin.QueryRow(f.ctx, `
		SELECT (SELECT count(*) FROM variable_entries WHERE organization_id = $1::uuid AND encode(ciphertext, 'escape') LIKE '%organization%')
		     + (SELECT count(*) FROM workloads WHERE id = $2::uuid AND env_vars::text LIKE '%"app"%')`, f.org, f.workload).Scan(&readable))
	if readable != 0 {
		t.Fatalf("%d values are stored as plain text", readable)
	}
}

// One application whose variables cannot be read must not stop the changes of the other ones on its node.
func TestUnreadableVariablesStopOnlyTheirApp(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f := newAdoptFixture(t)
	other := f.addWorkload("other")
	_, err := db.UpsertApplicationSharedVariable(f.ctx, f.app, f.org, f.workload, "TOKEN", "secret", true)
	f.must(err)
	f.deploy() // waits for the node
	_, _, err = db.DeployWorkloadReplicas(f.ctx, f.app, f.org, other, 80, db.AuditActor{})
	f.must(err)
	if got := len(f.plan(f.node)); got != 2 {
		t.Fatalf("the node receives %d apps, want 2", got)
	}

	// The variable was saved with another key.
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyB)
	plan := f.plan(f.node)
	if len(plan) != 1 || plan[0].WorkloadID != other {
		t.Fatalf("the node receives %+v, want only the other app", plan)
	}
	var message string
	f.must(f.admin.QueryRow(f.ctx, `SELECT last_error FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&message))
	if !strings.Contains(message, "TOKEN") || strings.Contains(message, "secret\"") {
		t.Fatalf("last_error = %q", message)
	}
	// Its page still opens, and a deploy says why it cannot start.
	if w, err := db.GetWorkload(f.ctx, f.app, f.org, f.workload); err != nil || w.VariablesError == nil {
		t.Fatalf("GetWorkload = %v, %v", w.VariablesError, err)
	}
	var unreadable *db.VariablesError
	if _, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, f.workload, 80, db.AuditActor{}); !errors.As(err, &unreadable) {
		t.Fatalf("deploy = %v", err)
	}
	// It can be stopped.
	f.must(db.StopWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	if got := len(f.plan(f.node)); got != 2 {
		t.Fatalf("the node receives %d changes, want the stop too", got)
	}

	// With the right key it starts by itself.
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f.deploy()
	if got := len(f.plan(f.node)); got != 2 {
		t.Fatalf("the node receives %d apps, want 2", got)
	}
}

// NORIX_ENV_STRICT: two levels cannot give different values to the same name.
func TestStrictVariables(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f := newAdoptFixture(t)
	s := f.scopes()
	_, err := db.UpsertOrganizationSharedVariable(f.ctx, f.app, f.org, "REGION", "eu", false)
	f.must(err)
	_, err = db.UpsertProjectSharedVariable(f.ctx, f.app, f.org, s.project, "REGION", "eu", false)
	f.must(err)
	t.Setenv("NORIX_ENV_STRICT", "1")
	f.deploy() // the same value is fine
	_, err = db.UpsertProjectSharedVariable(f.ctx, f.app, f.org, s.project, "REGION", "us", false)
	f.must(err)
	var conflict *db.VariablesError
	if _, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, f.workload, 80, db.AuditActor{}); !errors.As(err, &conflict) || !strings.Contains(err.Error(), "REGION") {
		t.Fatalf("deploy = %v", err)
	}
	t.Setenv("NORIX_ENV_STRICT", "")
	f.deploy()
}

// An application only receives what its own levels offer: not the store of another application or team.
func TestReferencesStayInTheirLevels(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f := newAdoptFixture(t)
	f.scopes()
	other := f.addWorkload("other")
	_, err := db.UpsertApplicationSharedVariable(f.ctx, f.app, f.org, other, "TOKEN", "of the other app", true)
	f.must(err)
	team, err := db.CreateTeam(f.ctx, f.app, f.org, "Data", "data")
	f.must(err)
	_, err = db.UpsertTeamSharedVariable(f.ctx, f.app, f.org, team.ID, "TOKEN", "of the other team", true)
	f.must(err)
	for _, scope := range []string{other, team.ID} {
		var store string
		f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM variable_stores WHERE scope_id = $1::uuid`, scope).Scan(&store))
		if _, err := db.UpsertWorkloadVariableRef(f.ctx, f.app, f.org, f.workload, store, "TOKEN", ""); !errors.Is(err, db.ErrVariableStoreNotFound) {
			t.Errorf("reference to a store of somebody else = %v", err)
		}
	}
}

// Saving an application must not copy the shared variables into it: later changes would not arrive.
func TestSavingDoesNotCopySharedVariables(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f := newAdoptFixture(t)
	_, err := db.UpsertOrganizationSharedVariable(f.ctx, f.app, f.org, "REGION", "eu", false)
	f.must(err)
	w, err := db.GetWorkload(f.ctx, f.app, f.org, f.workload)
	f.must(err)
	own := db.MergeEnvironmentUpdate(w.OwnEnvironment, db.MaskEnvironment(w.Environment))
	f.must(db.SetWorkloadEnvironment(f.ctx, f.app, f.org, f.workload, own))
	_, err = db.UpsertOrganizationSharedVariable(f.ctx, f.app, f.org, "REGION", "us", false)
	f.must(err)
	if got := f.env()["REGION"]; got != "us" {
		t.Fatalf("REGION = %q, want the new value", got)
	}
}
