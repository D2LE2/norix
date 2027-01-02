package db_test

import (
	"errors"
	"math"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestTheUseOfAComposeApp(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`UPDATE nodes SET app_usage = TRUE WHERE id = $1::uuid`, f.node)
	stackOn := func(node, name string) (id string) {
		t.Helper()
		f.must(f.admin.QueryRow(f.ctx, `INSERT INTO compose_stacks (organization_id, project_id, environment_id, name, git_url, assigned_node_id, services)
			SELECT organization_id, project_id, environment_id, $3, 'https://git.example.com/a.git', $2::uuid, '[{"name": "web"}, {"name": "db"}, {"name": "cache"}]' FROM workloads WHERE id = $1::uuid
			RETURNING id::text`, f.workload, node, name).Scan(&id))
		return id
	}
	away := f.addNode("node-2")
	stack, other := stackOn(f.node, "todo"), stackOn(away, "away")
	use := func(stack, service string, cpu float64, memory, limit int64) db.ObservedUsage {
		return db.ObservedUsage{StackID: stack, Service: service, CPUPercent: cpu, MemoryBytes: memory * mb, MemoryLimitBytes: limit * mb}
	}
	record := func(minutesAgo int, items ...db.ObservedUsage) {
		t.Helper()
		f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.node, items))
		f.exec(`UPDATE usage_samples SET ts = ts - make_interval(mins => $2) WHERE node_id = $1::uuid AND ts > NOW() - INTERVAL '10 seconds'`, f.node, minutesAgo)
	}
	// Each service has its highest use in another moment.
	record(20, use(stack, "web", 10, 300, 0), use(stack, "db", 5, 100, 0), use(stack, "cache", 1, 20, 64))
	record(10, use(stack, "web", 20, 100, 0), use(stack, "db", 5, 200, 0), use(stack, "cache", 1, 60, 64))
	// Without the cache, which stopped. The others are not of this node, or nobody knows them, or have two owners.
	record(0, use(stack, "web", 10, 214, 0), use(stack, "db", 2, 150, 0), use(other, "web", 1, 1, 0), use(stack, "unknown", 1, 1, 0),
		db.ObservedUsage{StackID: stack, Service: "web", ReplicaID: f.replica, MemoryBytes: 1}, use(stack, "web", 10, 5, 0))

	got, err := db.GetComposeUsage(f.ctx, f.app, f.org, stack)
	f.must(err)
	if got.Now == nil || got.Now.Memory != 364*mb || math.Abs(got.Now.CPU-12) > 0.01 || got.Now.MemoryLimit != 0 || got.Now.NodeMemory != 8192*mb || got.Now.MemoryNode != "node-1" {
		t.Fatalf("now: %+v", got.Now)
	}
	if got.MemoryPeak == nil || got.MemoryPeak.Value != float64(420*mb) || got.CPUPeak.Value != 26 {
		t.Errorf("the highest sum, and not the sum of the highest ones: %+v %+v", got.MemoryPeak, got.CPUPeak)
	}
	if len(got.Points) != 3 || got.Points[1].Memory != 360*mb {
		t.Errorf("points: %+v", got.Points)
	}
	if len(got.Services) != 2 || got.Services[0].Name != "db" || got.Services[1].Name != "web" || got.Services[1].Memory != 214*mb {
		t.Errorf("one that stopped does not count: %+v", got.Services)
	}

	stranger, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if _, err := db.GetComposeUsage(f.ctx, f.app, stranger, stack); !errors.Is(err, db.ErrUsageNotFound) {
		t.Errorf("another organization: %v", err)
	}
	if got, err := db.GetComposeUsage(f.ctx, f.app, f.org, other); err != nil || got.Now != nil || got.Old == nil {
		t.Errorf("on a node that does not measure: %+v %v", got, err)
	}

	check := func(period string) {
		t.Helper()
		page, err := db.GetMetricsPage(f.ctx, f.app, f.org, db.ParseMetricsPeriod(period))
		f.must(err)
		if len(page.Apps) != 1 || page.Apps[0].Kind != "compose" || page.Apps[0].Memory != 420*mb || page.Apps[0].Services != 3 || !page.Apps[0].Low {
			t.Errorf("%s: %+v", period, page.Apps)
		}
	}
	for _, period := range []string{"hour", "day", "week"} {
		check(period)
	}
	// A number that does not fit does not stop the summary of every organization.
	f.exec(`UPDATE usage_samples SET ts = ts - INTERVAL '1 hour' WHERE stack_id = $1::uuid`, stack)
	f.exec(`INSERT INTO usage_samples (organization_id, node_id, stack_id, service, cpu_percent, memory_bytes, memory_limit_bytes, ts)
		SELECT $1::uuid, $2::uuid, $3::uuid, name, 100, 9223372036854775807, 0, NOW() - INTERVAL '50 minutes' FROM unnest(ARRAY['web', 'db']) name`, f.org, f.node, other)
	f.exec(`DELETE FROM usage_quarters`)
	f.must(db.SaveUsageQuarters(f.ctx, f.admin))
	var saved int
	f.must(f.admin.QueryRow(f.ctx, `SELECT COUNT(*) FROM usage_quarters WHERE kind = 'compose' AND resource_id = $1::uuid`, stack).Scan(&saved))
	if saved == 0 {
		t.Error("the quarters have nothing of the app")
	}
	page, err := db.GetMetricsPage(f.ctx, f.app, f.org, db.ParseMetricsPeriod("day"))
	f.must(err)
	if len(page.Apps) != 2 || page.Apps[1].ID != stack || page.Apps[1].Memory != 420*mb {
		t.Errorf("from the quarters: %+v", page.Apps)
	}
}
