package db_test

import (
	"sync"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A new database goes to one node, and never to one that is paused (#677).
func TestNewDatabaseHasOneNode(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	paused, busy, bare := f.addNode("paused"), f.addNode("busy"), f.addNode("bare")
	_, err := f.admin.Exec(f.ctx, `UPDATE nodes SET cordoned = id = $1::uuid, docker_socket = id <> $2::uuid WHERE organization_id = $3::uuid`, paused, bare, f.org)
	f.must(err)
	database, err := db.CreateManagedDatabase(f.ctx, f.app, f.org, project, "", "postgres", "orders", "", 0)
	f.must(err)

	// What each node does when it asks for its work.
	ask := func(node string) int {
		items, err := db.ListDesiredManagedDatabasesForNode(f.ctx, f.app, f.org, node)
		f.must(err)
		return len(items)
	}
	for name, node := range map[string]string{"paused": paused, "without Docker": bare} {
		if n := ask(node); n != 0 {
			t.Errorf("the node %s got the database", name)
		}
	}
	var wait sync.WaitGroup
	got := make([]int, 2)
	for i, node := range []string{f.node, busy} {
		wait.Go(func() { got[i] = ask(node) })
	}
	wait.Wait()
	if got[0]+got[1] != 1 {
		t.Errorf("nodes with the database: %v", got)
	}

	// One that never had a node can be deleted.
	_, err = f.admin.Exec(f.ctx, `UPDATE managed_databases SET node_id = NULL, status = 'deleting' WHERE id = $1::uuid`, database.ID)
	f.must(err)
	if n := ask(paused); n != 1 {
		t.Error("nobody can confirm the deletion")
	}
}
