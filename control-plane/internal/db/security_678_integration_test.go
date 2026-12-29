package db_test

import (
	"errors"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A copy in Staging must not have the secrets of Production, and must follow the changes of its own.
func TestDuplicateLeavesTheSharedVariables(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f := newAdoptFixture(t)
	s := f.scopes()
	staging, err := db.CreateEnvironment(f.ctx, f.app, f.org, s.project, "Staging", "", db.AuditActor{})
	f.must(err)
	for environment, value := range map[string]string{s.environment: "of production", staging.ID: "of staging"} {
		_, err := db.UpsertEnvironmentSharedVariable(f.ctx, f.app, f.org, s.project, environment, "DATABASE_URL", value, true)
		f.must(err)
	}
	f.must(db.SetWorkloadEnvironment(f.ctx, f.app, f.org, f.workload, map[string]string{"OWN": "1"}))
	source, err := db.GetWorkload(f.ctx, f.app, f.org, f.workload)
	f.must(err)
	if source.Environment["DATABASE_URL"] != "of production" {
		t.Fatalf("this test proves nothing: %v", source.Environment)
	}
	second, err := db.DuplicateWorkload(f.ctx, f.app, f.org, source, staging.ID, "web", nil, db.AuditActor{})
	f.must(err)
	second, err = db.GetWorkload(f.ctx, f.app, f.org, second.ID)
	f.must(err)
	if len(second.OwnEnvironment) != 1 || second.OwnEnvironment["OWN"] != "1" || second.Environment["DATABASE_URL"] != "of staging" {
		t.Errorf("own %v, all %v", second.OwnEnvironment, second.Environment)
	}
}

// Going back to a version must not bring back a shared secret that somebody changed since.
func TestRollbackLeavesTheSharedVariables(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", keyA)
	f := newAdoptFixture(t)
	share := func(value string) {
		_, err := db.UpsertOrganizationSharedVariable(f.ctx, f.app, f.org, "KEY", value, true)
		f.must(err)
	}
	share("old")
	f.must(db.SetWorkloadEnvironment(f.ctx, f.app, f.org, f.workload, map[string]string{"OWN": "1"}))
	f.deploy()
	releases, err := db.ListWorkloadReleases(f.ctx, f.app, f.org, f.workload, 1)
	f.must(err)
	share("new")
	f.must(db.SetWorkloadEnvironment(f.ctx, f.app, f.org, f.workload, map[string]string{"OWN": "2"}))
	_, _, _, err = db.RollbackWorkloadToRelease(f.ctx, f.app, f.org, releases[0].ID, db.AuditActor{}, "")
	f.must(err)
	if got := f.env(); got["KEY"] != "new" || got["OWN"] != "1" {
		t.Errorf("variables = %v", got)
	}
}

// An environment from before 1.0.0 shares the network of Production: a pull request cannot live there.
func TestPreviewsAreAlwaysIsolated(t *testing.T) {
	f := newAdoptFixture(t)
	project := f.home().Projects[0].ID
	f.exec(`INSERT INTO environments (organization_id, project_id, name, slug, isolated) VALUES ($1::uuid, $2::uuid, 'Previews', 'previews', FALSE)`, f.org, project)
	first, err := db.PreviewEnvironment(f.ctx, f.app, f.org, project)
	f.must(err)
	again, err := db.PreviewEnvironment(f.ctx, f.app, f.org, project)
	f.must(err)
	var isolated bool
	var name string
	f.must(f.admin.QueryRow(f.ctx, `SELECT isolated, name FROM environments WHERE id = $1::uuid`, first).Scan(&isolated, &name))
	if !isolated || first != again || name != "Previews 2" {
		t.Errorf("environment %q, isolated %v, twice the same %v", name, isolated, first == again)
	}
}

// Every node knows the ids of the apps with a limit. Only the one that has the app says how it is.
func TestANodeOnlyReportsItsOwnApps(t *testing.T) {
	f := newAdoptFixture(t)
	report := func(node string) (status string, port int32) {
		f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, node, []db.ObservedWorkload{{
			ID: f.workload, Status: "failed", ContainerID: "other", HostPort: 31337, ObservedGeneration: f.row().Generation, LogLines: []string{"not mine"},
		}}))
		f.must(f.admin.QueryRow(f.ctx, `SELECT status, COALESCE(host_port, 0) FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&status, &port))
		return status, port
	}
	if status, port := report(f.addNode("node-2")); status != "running" || port == 31337 || f.row().ContainerID != "c1" {
		t.Errorf("another node changed the app: %s, port %d, %+v", status, port, f.row())
	}
	var lines int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM workload_logs WHERE workload_id = $1::uuid AND line = 'not mine'`, f.workload).Scan(&lines))
	if lines != 0 {
		t.Error("another node wrote in the log of the app")
	}
	// An old agent reports with the id of the app.
	if status, port := report(f.node); status != "failed" || port != 31337 {
		t.Errorf("its own node: %s, port %d", status, port)
	}
}

func TestANodeOnlyReportsItsOwnBuilds(t *testing.T) {
	f := newAdoptFixture(t)
	var build string
	f.must(f.admin.QueryRow(f.ctx, `INSERT INTO builds (organization_id, workload_id, git_url, git_ref, status, assigned_node_id)
		VALUES ($1::uuid, $2::uuid, 'https://example.com/a.git', 'main', 'building', $3::uuid) RETURNING id::text`, f.org, f.workload, f.node).Scan(&build))
	f.must(db.ApplyObservedBuild(f.ctx, f.app, f.org, db.ObservedBuild{ID: build, NodeID: f.addNode("node-2"), Status: "failed"}, db.AuditActor{}))
	f.buildIs(build, "building")
	f.must(db.ApplyObservedBuild(f.ctx, f.app, f.org, db.ObservedBuild{ID: build, NodeID: f.node, Status: "failed"}, db.AuditActor{}))
	f.buildIs(build, "failed")
}

func (f *adoptFixture) buildIs(id, want string) {
	f.t.Helper()
	var status string
	f.must(f.admin.QueryRow(f.ctx, `SELECT status FROM builds WHERE id = $1::uuid`, id).Scan(&status))
	if status != want {
		f.t.Errorf("build = %s, want %s", status, want)
	}
}

// Somebody who is no longer an admin cannot enter again with a link that they made before.
func TestInvitationsEndWithTheirAdmin(t *testing.T) {
	stamp := time.Now().Format("150405.000000")
	for name, end := range map[string]func(f *adoptFixture, person string, owner db.AuditActor) error{
		"removed": func(f *adoptFixture, person string, owner db.AuditActor) error {
			return db.RemovePerson(f.ctx, f.app, f.org, person, owner)
		},
		"demoted": func(f *adoptFixture, person string, owner db.AuditActor) error {
			return db.ChangeRole(f.ctx, f.app, f.org, person, "member", owner)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFixture(t)
			var owner db.AuditActor
			f.must(f.admin.QueryRow(f.ctx, `SELECT id::text, email FROM users WHERE organization_id = $1::uuid`, f.org).Scan(&owner.UserID, &owner.Email))
			admin, err := db.FindOrCreateSSOUser(f.ctx, f.admin, f.org, name+stamp+"@example.com", "Admin")
			f.must(err)
			f.must(db.ChangeRole(f.ctx, f.app, f.org, admin.ID, "admin", owner))
			theirs, err := db.CreateInvitation(f.ctx, f.app, f.admin, f.org, "second"+name+stamp+"@example.com", "admin", db.AuditActor{UserID: admin.ID, Email: admin.Email})
			f.must(err)
			other, err := db.CreateInvitation(f.ctx, f.app, f.admin, f.org, "third"+name+stamp+"@example.com", "member", owner)
			f.must(err)
			f.must(end(f, admin.ID, owner))
			if err := db.AcceptInvitation(f.ctx, f.admin, theirs, "Second", "hash"); !errors.Is(err, db.ErrInvitationInvalid) {
				t.Errorf("the link still works: %v", err)
			}
			f.must(db.AcceptInvitation(f.ctx, f.admin, other, "Third", "hash"))
		})
	}
}
