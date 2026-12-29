package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestWorkloadHasTheAddressOfItsServer(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `UPDATE workloads SET assigned_node_id = $2::uuid WHERE id = $1::uuid RETURNING project_id::text`, f.workload, f.node).Scan(&project))
	beat := func(address string) {
		t.Helper()
		f.must(db.RecordHeartbeat(f.ctx, f.app, f.org, f.node, "online", &db.NodeCapabilities{CPUCores: 1, MemoryTotalMB: 512, Address: address}, 0, 0, 0, 0, nil, nil))
	}
	check := func(want string) {
		t.Helper()
		workloads, err := db.ListWorkloads(f.ctx, f.app, f.org, project, "")
		f.must(err)
		for _, workload := range workloads {
			if workload.ID == f.workload {
				if workload.NodeAddress != want {
					t.Fatalf("address %q, want %q", workload.NodeAddress, want)
				}
				return
			}
		}
		t.Fatal("the application is not in the list")
	}
	beat("192.0.2.7")
	check("192.0.2.7")
	beat("") // Not known: the previous one stays.
	check("192.0.2.7")
	beat("192.0.2.8")
	check("192.0.2.8")
}
