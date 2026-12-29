package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestAFailedUpdateSaysIfThePreviousVersionAnswers(t *testing.T) {
	f := newAdoptFixture(t)
	for _, c := range []struct {
		name, status, container, node string
		ready, want                   bool
	}{
		{"running", "running", "c1", "online", true, true},
		{"the previous container answers", "failed", "c1", "online", true, true},
		{"the previous container does not answer", "failed", "c1", "online", false, false},
		{"the first deploy failed", "failed", "", "online", true, false},
		{"its server is offline", "failed", "c1", "offline", true, false},
		{"stopped", "stopped", "c1", "online", true, false},
	} {
		var project string
		f.must(f.admin.QueryRow(f.ctx, `UPDATE workloads SET status = $2 WHERE id = $1::uuid RETURNING project_id::text`, f.workload, c.status).Scan(&project))
		for _, step := range []struct {
			query string
			args  []any
		}{
			{`UPDATE workload_replicas SET assigned_node_id = $2::uuid, container_id = $3, ready = $4 WHERE workload_id = $1::uuid`, []any{f.workload, f.node, c.container, c.ready}},
			{`UPDATE nodes SET status = $2 WHERE id = $1::uuid`, []any{f.node, c.node}},
		} {
			_, err := f.admin.Exec(f.ctx, step.query, step.args...)
			f.must(err)
		}
		workloads, err := db.ListWorkloads(f.ctx, f.app, f.org, project, "")
		f.must(err)
		found := false
		for _, workload := range workloads {
			if workload.ID == f.workload {
				found = true
				if workload.Ready != c.want {
					t.Errorf("%s: ready %v, want %v", c.name, workload.Ready, c.want)
				}
			}
		}
		if !found {
			t.Fatal("the application is not in the list")
		}
	}
}
