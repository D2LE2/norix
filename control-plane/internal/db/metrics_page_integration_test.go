package db_test

import (
	"fmt"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestTheLastHourOfEachNode(t *testing.T) {
	f := newAdoptFixture(t)
	sample := func(name string, value float64, minutesAgo int) {
		f.exec(`INSERT INTO metric_samples (organization_id, node_id, name, value, ts)
			VALUES ($1::uuid, $2::uuid, $3, $4, date_trunc('minute', NOW()) - make_interval(mins => $5))`, f.org, f.node, name, value, minutesAgo)
	}
	for _, minutes := range []int{90, 10, 5} {
		sample("node_cpu_usage_percent", 20, minutes)
		sample("node_cpu_usage_percent", 40, minutes)
		sample("node_memory_free_mb", 1000, minutes)
	}
	f.exec(`INSERT INTO ops_alert_events (organization_id, kind, severity, message, resource_type, resource_id) VALUES
		($1::uuid, 'deploy.failed', 'warning', 'x', 'workload', $2), ($1::uuid, 'node.down', 'critical', 'x', 'node', 'gone')`, f.org, f.workload)

	page, err := db.GetMetricsPage(f.ctx, f.app, f.org)
	f.must(err)
	if len(page.Nodes) != 1 || len(page.Nodes[0].Points) != 2 {
		t.Fatalf("one node with two minutes of the last hour: %+v", page.Nodes)
	}
	first, second := page.Nodes[0].Points[0], page.Nodes[0].Points[1]
	if first.CPU != 30 || first.MemoryFreeMB != 1000 || second.At-first.At != 300 {
		t.Fatalf("the average of each minute, oldest first: %+v", page.Nodes[0].Points)
	}
	if len(page.Failures) != 2 || page.Failures[0].Name != "" || page.Failures[1].Name != "web" || page.Failures[1].ProjectID == "" {
		t.Fatalf("what failed, newest first, with its name: %+v", page.Failures)
	}

	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	page, err = db.GetMetricsPage(f.ctx, f.app, other)
	f.must(err)
	if len(page.Nodes) != 0 || len(page.Failures) != 0 {
		t.Fatalf("another organization sees %+v", page)
	}

	// The time decides what stays, and not how many samples there are.
	f.must(db.RetainMetricSamples(f.ctx, f.admin, db.MetricRetention))
	f.exec(`UPDATE metric_samples SET ts = NOW() - INTERVAL '3 hours' WHERE node_id = $1::uuid AND ts < NOW() - INTERVAL '1 hour'`, f.node)
	f.must(db.RetainMetricSamples(f.ctx, f.admin, db.MetricRetention))
	var left int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM metric_samples WHERE node_id = $1::uuid`, f.node).Scan(&left))
	if left != 6 {
		t.Fatalf("samples left: %d, want 6", left)
	}
}

func TestSearchFindsAnOldLineWithItsTime(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`INSERT INTO workload_logs (organization_id, workload_id, line, created_at)
		VALUES ($1::uuid, $2::uuid, 'Connected to 100% of Redis', NOW() - INTERVAL '2 hours')`, f.org, f.workload)
	f.exec(fmt.Sprintf(`INSERT INTO workload_logs (organization_id, workload_id, line)
		SELECT $1::uuid, $2::uuid, 'request ' || i FROM generate_series(1, %d) i`, 600), f.org, f.workload)
	search := func(level, text string) []db.LogSegment {
		t.Helper()
		got, err := db.QueryLogSegmentsFiltered(f.ctx, f.app, f.org, "", "", level, text, 50)
		f.must(err)
		return got
	}
	got := search("", " 100% of redis ")
	if len(got) != 1 || got[0].WorkloadID != f.workload {
		t.Fatalf("an old line: %+v", got)
	}
	newest := search("", "request 600")
	if len(newest) != 1 || newest[0].TS.Sub(got[0].TS).Hours() < 1.9 {
		t.Fatalf("each line has its own time: %v and %v", got[0].TS, newest)
	}
	if got := search("error", "redis"); len(got) != 0 {
		t.Fatalf("a line without a level is not an error: %+v", got)
	}
}
