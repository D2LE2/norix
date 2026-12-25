package db_test

import (
	"errors"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) listed() db.Workload {
	f.t.Helper()
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	workloads, err := db.ListWorkloads(f.ctx, f.app, f.org, project, "")
	f.must(err)
	for _, workload := range workloads {
		if workload.ID == f.workload {
			return workload
		}
	}
	f.t.Fatal("the application is not in the list")
	return db.Workload{}
}

func (f *adoptFixture) chooseNode(node *string) (db.Workload, error) {
	f.t.Helper()
	workload := f.listed()
	workload.PreferredNodeID = node
	return db.UpdateWorkload(f.ctx, f.app, f.org, workload, db.AuditActor{})
}

// The application goes to the chosen node, keeps answering on the old one, and leaves a dead node (#574).
func TestChosenNode(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.addNode("node-2")
	// Without a choice, the score would never pick this node.
	_, err := f.admin.Exec(f.ctx, `UPDATE nodes SET memory_free_mb = 100 WHERE id = $1::uuid`, second)
	f.must(err)
	f.deploy()
	if f.assigned() != f.node {
		t.Fatal("fixture: the automatic choice changed")
	}

	_, err = f.chooseNode(&second)
	f.must(err)
	f.deploy()
	if f.assigned() != second {
		t.Fatal("the application did not go to the chosen node")
	}
	if items := f.plan(f.node); len(items) != 0 {
		t.Fatalf("the old copy stops before the new one works: %+v", items)
	}
	f.reportFrom(second, f.replica, "running", "c2", f.row().Generation)
	f.mustRemove(f.node, f.replica)

	got := f.listed()
	if len(got.Replicas) != 1 || got.Replicas[0].NodeName != "node-2" || !got.Replicas[0].Ready {
		t.Fatalf("replicas: %+v", got.Replicas)
	}

	// A client that does not know the field.
	kept, err := f.chooseNode(nil)
	f.must(err)
	if *kept.PreferredNodeID != second || *f.listed().PreferredNodeID != second {
		t.Fatal("an update without the field lost the choice")
	}

	f.setNode(second, "offline")
	_, err = db.RescheduleOrphanReplicas(f.ctx, f.app, f.org)
	f.must(err)
	if f.assigned() != f.node {
		t.Fatal("the application stayed on a dead node")
	}

	automatic := ""
	_, err = f.chooseNode(&automatic)
	f.must(err)
	if *f.listed().PreferredNodeID != "" {
		t.Fatal("the choice stayed")
	}
}

func TestChosenNodeOfAnotherOrganization(t *testing.T) {
	f := newAdoptFixture(t)
	other, _ := seedTenant(t, f.ctx, f.admin, "other", "other"+time.Now().Format("150405.000000")+"@example.com")
	mine := f.org
	f.org = other
	foreign := f.addNode("foreign")
	f.org = mine
	for _, node := range []string{foreign, "not-an-id"} {
		if _, err := f.chooseNode(&node); !errors.Is(err, db.ErrPreferredNodeNotFound) {
			t.Fatalf("%s: %v", node, err)
		}
	}
}
