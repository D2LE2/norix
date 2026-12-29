package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestAProjectSaysHowManyApplicationsFailed(t *testing.T) {
	f := newAdoptFixture(t)
	for status, want := range map[string]int32{"running": 0, "failed": 1, "stopped": 0} {
		var project string
		f.must(f.admin.QueryRow(f.ctx, `UPDATE workloads SET status = $2 WHERE id = $1::uuid RETURNING project_id::text`, f.workload, status).Scan(&project))
		projects, err := db.ListProjects(f.ctx, f.app, f.org)
		f.must(err)
		found := false
		for _, item := range projects {
			if item.ID == project {
				found = true
				if item.FailedWorkloads != want {
					t.Errorf("%s: %d failed, want %d", status, item.FailedWorkloads, want)
				}
			}
		}
		if !found {
			t.Fatal("the project is not in the list")
		}
	}
}
