package db_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestTheMemoryOfADatabase(t *testing.T) {
	f := newAdoptFixture(t)
	one := func(sql string, args ...any) (value string) {
		t.Helper()
		f.must(f.admin.QueryRow(f.ctx, sql, args...).Scan(&value))
		return value
	}
	f.exec(`UPDATE nodes SET app_usage = TRUE, memory_total_mb = 8000, docker_socket = TRUE, status = 'online' WHERE id = $1::uuid`, f.node)
	project := one(`SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload)
	create := func(name string, mb int64) db.ManagedDatabase {
		t.Helper()
		item, err := db.CreateManagedDatabase(f.ctx, f.app, f.org, project, "", "postgres", name, "", mb)
		f.must(err)
		return item
	}
	refused := func(says string, err error) {
		t.Helper()
		if !errors.Is(err, db.ErrManagedOperation) || !strings.Contains(err.Error(), says) {
			t.Errorf("want %q, got %v", says, err)
		}
	}
	set := func(id string, mb int64) error {
		return db.SetManagedDatabaseMemory(f.ctx, f.app, f.org, id, mb, db.AuditActor{Email: "owner@example.com"})
	}
	_, err := db.CreateManagedDatabase(f.ctx, f.app, f.org, project, "", "postgres", "tiny", "", 10)
	refused("64 MB or more", err)

	old, shop := create("old", 0), create("shop", 512)
	wanted := func(id string) int64 {
		t.Helper()
		items, err := db.ListDesiredManagedDatabasesForNode(f.ctx, f.app, f.org, f.node)
		f.must(err)
		for _, item := range items {
			if item.ID == id {
				return item.MemoryLimitMB
			}
		}
		t.Fatalf("the node does not have %s", id)
		return 0
	}
	if wanted(old.ID) != 0 || wanted(shop.ID) != 512 {
		t.Error("the node gets another limit")
	}
	usage := func() db.Usage {
		t.Helper()
		got, err := db.GetDatabaseUsage(f.ctx, f.app, f.org, shop.ID)
		f.must(err)
		return got
	}
	free := usage().Room.FreeMB
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.node, []db.ObservedUsage{{DatabaseID: shop.ID, MemoryBytes: 342 << 20, MemoryLimitBytes: 512 << 20}}))
	page, err := db.GetMetricsPage(f.ctx, f.app, f.org, db.ParseMetricsPeriod("hour"))
	f.must(err)
	if len(page.Apps) != 1 || page.Apps[0].Kind != "database" || page.Apps[0].ID != shop.ID || page.Apps[0].Memory != 342<<20 || page.Apps[0].MemoryLimit != 512<<20 {
		t.Errorf("the metrics have %+v", page.Apps)
	}
	refused("shop uses 342 MB now", set(shop.ID, 370))
	refused("has 8000 MB in total", set(shop.ID, 8000))
	if wanted(shop.ID) != 512 {
		t.Error("a refused change was saved")
	}
	f.must(set(shop.ID, 768))
	f.must(set(shop.ID, 768))
	if wanted(shop.ID) != 768 || usage().Room.FreeMB != free-256 {
		t.Errorf("after the change: %d MB, and %d free, before %d", wanted(shop.ID), usage().Room.FreeMB, free)
	}
	nodes, err := db.ListSchedulableNodes(f.ctx, f.app, f.org)
	f.must(err)
	var reserved int64
	for _, node := range nodes {
		if node.ID == f.node {
			reserved = node.AssignedMemoryMB
		}
	}
	f.must(set(shop.ID, 0))
	if nodes, err = db.ListSchedulableNodes(f.ctx, f.app, f.org); err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if node.ID == f.node && node.AssignedMemoryMB != reserved-768 {
			t.Errorf("an app would go to a full node: %d MB reserved, and %d before", node.AssignedMemoryMB, reserved)
		}
	}
	if got := one(`SELECT string_agg(metadata->>'from_mb' || '-' || (metadata->>'to_mb'), ' ' ORDER BY created_at) FROM audit_events WHERE action = 'database.memory_set' AND resource_id = $1`, shop.ID); got != "512-768 768-0" {
		t.Errorf("the audit has %q", got)
	}

	f.exec(`UPDATE nodes SET app_usage = FALSE WHERE id = $1::uuid`, f.node)
	refused("needs a newer agent", set(shop.ID, 768))
	f.must(set(shop.ID, 0))
	f.exec(`UPDATE nodes SET app_usage = TRUE WHERE id = $1::uuid`, f.node)
	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if err := db.SetManagedDatabaseMemory(f.ctx, f.app, other, shop.ID, 768, db.AuditActor{}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("another organization: %v", err)
	}

	// The node that asks first takes a new database, unless it has no room and another one has.
	big := f.node
	small := f.addNode("small")
	f.exec(`UPDATE nodes SET memory_total_mb = 100 WHERE id = $1::uuid`, small)
	takes := func(node, id string) bool {
		t.Helper()
		_, err := db.EnsureProvisioningDatabases(f.ctx, f.app, f.org, node)
		f.must(err)
		return one(`SELECT COALESCE(node_id::text, '') FROM managed_databases WHERE id = $1::uuid`, id) == node
	}
	f.exec(`UPDATE nodes SET memory_total_mb = 99000 WHERE id = $1::uuid`, big)
	next := create("next", 1024)
	if takes(small, next.ID) || !takes(big, next.ID) {
		t.Error("the database went to a node without room")
	}
	f.exec(`UPDATE nodes SET memory_total_mb = 200 WHERE id = $1::uuid`, big)
	if last := create("last", 1024); !takes(small, last.ID) {
		t.Error("without room in any node, the database waits forever")
	}
	if free := create("free", 0); !takes(small, free.ID) {
		t.Error("one without a limit goes to any node")
	}
}
