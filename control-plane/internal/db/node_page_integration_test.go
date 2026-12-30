package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestWhatANodeRuns(t *testing.T) {
	f := newAdoptFixture(t)
	list := func(org string) []db.NodeResource {
		t.Helper()
		got, err := db.ListNodeResources(f.ctx, f.app, org, f.node)
		f.must(err)
		return got
	}
	got := list(f.org)
	if len(got) != 1 || got[0].Kind != "app" || got[0].Name != "web" || got[0].Replicas != 1 || got[0].MemoryMB != 64 || got[0].Stays {
		t.Fatalf("one app: %+v", got)
	}

	f.exec(`UPDATE workloads SET volume_mounts = '[{"name":"data","mount_path":"/data"}]' WHERE id = $1::uuid`, f.workload)
	f.exec(`INSERT INTO compose_stacks (organization_id, project_id, environment_id, name, git_url, assigned_node_id, status, desired_action)
		SELECT organization_id, project_id, environment_id, 'shop', 'https://example.com/a.git', $2::uuid, 'running', 'up' FROM workloads WHERE id = $1::uuid`, f.workload, f.node)
	got = list(f.org)
	if len(got) != 2 || got[0].Name != "shop" || got[0].Kind != "compose" || !got[0].Stays || !got[1].Stays {
		t.Fatalf("with data: %+v", got)
	}
	// The page and the server say the same about what blocks the removal, and about what stays.
	names, err := db.AssignedToNode(f.ctx, f.app, f.org, f.node)
	f.must(err)
	stay, err := db.ListStatefulNamesOnNode(f.ctx, f.app, f.org, f.node)
	f.must(err)
	if len(names) != 2 || len(stay) != 2 {
		t.Fatalf("removal: %v, stay: %v", names, stay)
	}

	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if got := list(other); len(got) != 0 {
		t.Fatalf("another organization sees %+v", got)
	}
	if _, err := db.ListNodeResources(f.ctx, f.app, f.org, "nothing"); err != nil {
		t.Fatal(err)
	}
}
