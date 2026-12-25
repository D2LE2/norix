package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A push that does not build must not mark as failed the version that keeps running (#540).
func TestFailedBuildKeepsTheRunningVersion(t *testing.T) {
	for _, running := range []bool{true, false} {
		f := newAdoptFixture(t)
		if !running {
			f.exec(`UPDATE workload_replicas SET container_id = '', status = 'pending' WHERE id = $1::uuid`, f.replica)
		}
		f.exec(`UPDATE workloads SET status = 'building' WHERE id = $1::uuid`, f.workload)
		var build string
		f.must(f.admin.QueryRow(f.ctx, `
			INSERT INTO builds (organization_id, workload_id, git_url, git_ref, dockerfile_path, status, assigned_node_id)
			VALUES ($1::uuid, $2::uuid, 'https://example.com/a.git', 'main', 'Dockerfile', 'building', $3::uuid) RETURNING id::text`,
			f.org, f.workload, f.node).Scan(&build))
		f.must(db.ApplyObservedBuild(f.ctx, f.app, f.org, db.ObservedBuild{ID: build, Status: "failed", Message: "npm error"}, db.AuditActor{}))

		var status, message string
		f.must(f.admin.QueryRow(f.ctx, `SELECT status, last_error FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&status, &message))
		want := "failed"
		if running {
			want = "running"
		}
		if status != want || message != "npm error" {
			t.Errorf("running=%v: application %q (%s)", running, status, message)
		}
		if replica := f.row(); running && (replica.Status != "running" || replica.Action != "none" || replica.ContainerID != "c1") {
			t.Errorf("replica %+v", replica)
		}
	}
}
