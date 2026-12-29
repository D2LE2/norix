package db_test

import (
	"errors"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) nodeOffline() {
	f.t.Helper()
	_, err := f.admin.Exec(f.ctx, `UPDATE nodes SET status = 'offline' WHERE id = $1::uuid`, f.node)
	f.must(err)
}

func (f *adoptFixture) delete() {
	f.t.Helper()
	f.must(db.DeleteWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
}

func (f *adoptFixture) purge() {
	f.t.Helper()
	_, err := db.PurgeDeletingWorkloads(f.ctx, f.app, f.org)
	f.must(err)
}

func (f *adoptFixture) exists() (found bool) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `SELECT EXISTS(SELECT 1 FROM workloads WHERE id = $1::uuid)`, f.workload).Scan(&found))
	return found
}

func TestDeleteOnDeadNodeDoesNotStartAnotherContainer(t *testing.T) {
	f := newAdoptFixture(t)
	f.addNode("node-2")
	f.nodeOffline()
	f.delete()
	_, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if got := f.row(); got.Action != "stop" || got.ContainerID != "c1" {
		t.Fatalf("a deleted app was scheduled again: %+v", got)
	}
}

func TestStoppedAppStaysStoppedWhenItsNodeDies(t *testing.T) {
	f := newAdoptFixture(t)
	f.addNode("node-2")
	f.must(db.StopWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	f.ack("stopped", "c1")
	f.nodeOffline()
	_, err := db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if got := f.row(); got.Status != "stopped" || got.Action != "none" {
		t.Fatalf("a stopped app was started on another node: %+v", got)
	}
}

func TestDeployCannotReviveADeletedApp(t *testing.T) {
	f := newAdoptFixture(t)
	f.delete()
	_, _, err := db.DeployWorkloadReplicas(f.ctx, f.app, f.org, f.workload, 80, db.AuditActor{})
	if err == nil {
		t.Error("deploy accepted while deleting")
	}
	if got := f.row(); got.Action != "stop" {
		t.Fatalf("deploy revived the replica: %+v", got)
	}
}

func TestReadinessFailureIsStored(t *testing.T) {
	f := newAdoptFixture(t)
	f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, f.node, []db.ObservedWorkload{{
		ID: f.replica, Status: "unready", ContainerID: "c1", ObservedGeneration: f.row().Generation, ProbeStatusJSON: `{"readiness":"fail"}`,
	}}))
}

func (f *adoptFixture) domain() (id string) {
	f.t.Helper()
	route, err := db.AssignDomain(f.ctx, f.app, f.org, f.workload, "app.localhost", "internal", db.AuditActor{})
	f.must(err)
	f.edge(route.ID, "active")
	return route.ID
}

func (f *adoptFixture) edge(domainID, status string) {
	f.t.Helper()
	f.must(db.ApplyObservedEdge(f.ctx, f.app, f.org, db.ObservedEdge{
		Status: "active", RouteStatuses: map[string]string{domainID: status},
	}, db.AuditActor{}))
}

func (f *adoptFixture) edgeAction() string {
	f.t.Helper()
	plan, err := db.GetDesiredEdgePlan(f.ctx, f.app, f.org, f.node)
	f.must(err)
	for _, route := range plan.Routes {
		if route.Hostname == "app.localhost" {
			return route.Action
		}
	}
	return ""
}

func TestDeleteTakesTheRouteOffTheEdgeBeforePurging(t *testing.T) {
	f := newAdoptFixture(t)
	id := f.domain()
	f.delete()
	if got := f.edgeAction(); got != "delete" {
		t.Fatalf("edge action = %q", got)
	}
	f.ack("stopped", "")
	if !f.exists() {
		t.Fatal("purged while the proxy still had the route")
	}
	f.edge(id, "deleted")
	f.purge()
	if f.exists() {
		t.Fatal("not purged after container and route were gone")
	}
}

func TestStopKeepsTheDomain(t *testing.T) {
	f := newAdoptFixture(t)
	id := f.domain()
	f.must(db.StopWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	f.ack("stopped", "c1")
	if got := f.edgeAction(); got != "delete" {
		t.Fatalf("edge action = %q", got)
	}
	f.edge(id, "deleted")
	f.deploy()
	f.ack("running", "c1")
	if got := f.edgeAction(); got != "upsert" {
		t.Fatalf("the domain did not come back after Start: %q", got)
	}
}

func (f *adoptFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.admin.Exec(f.ctx, sql, args...)
	f.must(err)
}

func (f *adoptFixture) listedStatus() string {
	f.t.Helper()
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	items, err := db.ListWorkloads(f.ctx, f.app, f.org, project, "")
	f.must(err)
	for _, item := range items {
		if item.ID == f.workload {
			return item.Status
		}
	}
	return "hidden"
}

// The purge needs proof that nothing is left on the node.
func TestPurgePredicate(t *testing.T) {
	f := newAdoptFixture(t)
	for _, test := range []struct {
		name, workload, replica string
		noNode, purged          bool
	}{
		{"not deleting", `status = 'stopped'`, `status = 'stopped', desired_action = 'none'`, true, false},
		{"stop requested, no answer", `status = 'deleting'`, `status = 'stopped', desired_action = 'stop'`, false, false},
		{"agent could not stop it", `status = 'deleting'`, `status = 'running', desired_action = 'stop'`, false, false},
		{"nobody asked it to stop", `status = 'deleting'`, `status = 'running', desired_action = 'none'`, false, false},
		{"readiness failing", `status = 'deleting'`, `status = 'unready', desired_action = 'none'`, false, false},
		{"node removed", `status = 'deleting'`, `status = 'deleting', desired_action = 'stop'`, true, true},
	} {
		f.exec(`UPDATE workloads SET `+test.workload+` WHERE id = $1::uuid`, f.workload)
		f.exec(`UPDATE workload_replicas SET `+test.replica+`, assigned_node_id = CASE WHEN $2 THEN NULL ELSE $3::uuid END WHERE id = $1::uuid`,
			f.replica, test.noNode, f.node)
		f.purge()
		if got := !f.exists(); got != test.purged {
			t.Fatalf("%s: purged = %v", test.name, got)
		}
	}
}

func TestDeleteIsVisibleAndIdempotent(t *testing.T) {
	f := newAdoptFixture(t)
	f.delete()
	if got := f.listedStatus(); got != "deleting" {
		t.Fatalf("listed as %q", got)
	}
	generation := f.row().Generation
	f.delete()
	if got := f.row().Generation; got != generation {
		t.Fatalf("second delete raised the generation %d -> %d", generation, got)
	}
	f.report("stopped", "", generation)
	if f.exists() {
		t.Fatal("not purged after the ack")
	}
}

func TestOrphanedNeedsAnExplicitForce(t *testing.T) {
	f := newAdoptFixture(t)
	force := func() error { return db.ForceDeleteWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}) }
	refused := func(when string) {
		t.Helper()
		if err := force(); !errors.Is(err, db.ErrWorkloadNotOrphaned) {
			t.Fatalf("%s: force = %v", when, err)
		}
	}
	refused("running")
	f.delete()
	refused("node online")
	f.nodeOffline()
	refused("node just went offline")
	if got := f.listedStatus(); got != "deleting" {
		t.Fatalf("listed as %q", got)
	}

	f.exec(`UPDATE workload_replicas SET updated_at = NOW() - INTERVAL '1 hour' WHERE id = $1::uuid`, f.replica)
	f.purge()
	if got := f.listedStatus(); got != "orphaned" {
		t.Fatalf("listed as %q", got)
	}
	f.exec(`UPDATE nodes SET status = 'online' WHERE id = $1::uuid`, f.node)
	refused("node came back")
	f.nodeOffline()
	f.must(force())
	if f.exists() {
		t.Fatal("force left the row")
	}
	var left string
	f.must(f.admin.QueryRow(f.ctx, `
		SELECT metadata->>'unconfirmed_containers' FROM audit_events
		WHERE organization_id = $1::uuid AND action = 'workload.force_deleted'`, f.org).Scan(&left))
	if left != "node-1:c1" {
		t.Fatalf("audit = %q", left)
	}
}

func TestExpiredPreviewStopsItsContainer(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`UPDATE workloads SET name = 'pr-7', git_url = 'https://github.com/Acme/web.git' WHERE id = $1::uuid`, f.workload)
	f.exec(`INSERT INTO pr_previews (organization_id, project_id, repo, pr_number, status, expires_at)
		SELECT organization_id, project_id, 'acme/web', 7, 'ready', NOW() - INTERVAL '1 minute' FROM workloads WHERE id = $1::uuid`, f.workload)
	_, err := db.GCExpiredPRPreviews(f.ctx, f.app, f.org)
	f.must(err)
	if got := f.desired(); got.Action != "stop" || got.KeepContainer {
		t.Fatalf("preview container keeps running: %+v", got)
	}
}

func TestBuildThatEndsDuringADeleteChangesNothing(t *testing.T) {
	for _, status := range []string{"succeeded", "failed"} {
		t.Run(status, func(t *testing.T) {
			f := newAdoptFixture(t)
			var build string
			f.must(f.admin.QueryRow(f.ctx, `
				INSERT INTO builds (organization_id, workload_id, git_url, git_ref, dockerfile_path, status, assigned_node_id)
				VALUES ($1::uuid, $2::uuid, 'https://example.com/a.git', 'main', 'Dockerfile', 'building', $3::uuid) RETURNING id::text`,
				f.org, f.workload, f.node).Scan(&build))
			f.delete()
			f.must(db.ApplyObservedBuild(f.ctx, f.app, f.org, db.ObservedBuild{ID: build, Status: status, Image: "x:1"}, db.AuditActor{}))
			f.purge()
			if !f.exists() || f.listedStatus() != "deleting" || f.row().Action != "stop" {
				t.Fatalf("exists=%v row=%+v", f.exists(), f.row())
			}
		})
	}
}

func TestProjectWithApplicationsIsNotDeleted(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	remove := func() error { return db.DeleteProject(f.ctx, f.app, f.org, project, db.AuditActor{}) }
	if err := remove(); !errors.Is(err, db.ErrProjectNotEmpty) {
		t.Fatalf("with a running app: %v", err)
	}
	f.delete()
	if err := remove(); !errors.Is(err, db.ErrProjectNotEmpty) {
		t.Fatalf("while the app is being deleted: %v", err)
	}
	f.ack("stopped", "")
	f.must(remove())
}

// Destroying a preview by hand must stop its container, like the TTL does (#292).
func TestDestroyedPreviewStopsItsContainer(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	destroy := func(pr int32) (db.PRPreview, error) {
		return db.DestroyPRPreview(f.ctx, f.app, f.org, project, "acme/web", pr, db.AuditActor{})
	}
	if _, err := destroy(7); !errors.Is(err, db.ErrPreviewNotFound) {
		t.Fatalf("unknown preview: %v", err)
	}
	f.exec(`UPDATE workloads SET name = 'pr-7', git_url = 'https://github.com/Acme/web.git' WHERE id = $1::uuid`, f.workload)
	f.exec(`INSERT INTO pr_previews (organization_id, project_id, repo, pr_number, status, github_comment_id, expires_at)
		SELECT organization_id, project_id, 'acme/web', 7, 'ready', 99, NOW() + INTERVAL '1 hour' FROM workloads WHERE id = $1::uuid`, f.workload)
	preview, err := destroy(7)
	f.must(err)
	if preview.Status != "destroyed" || preview.GithubCommentID != 99 {
		t.Fatalf("preview = %+v", preview)
	}
	if got := f.desired(); got.Action != "stop" || got.KeepContainer {
		t.Fatalf("preview container keeps running: %+v", got)
	}
	if _, err := destroy(7); err != nil {
		t.Fatalf("second destroy: %v", err)
	}
}
