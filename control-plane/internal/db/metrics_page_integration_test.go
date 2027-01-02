package db_test

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5"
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

	page, err := db.GetMetricsPage(f.ctx, f.app, f.org, db.ParseMetricsPeriod("never"))
	f.must(err)
	if page.Period != "hour" || len(page.Nodes) != 1 || len(page.Nodes[0].Points) != 2 {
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
	page, err = db.GetMetricsPage(f.ctx, f.app, other, db.ParseMetricsPeriod("hour"))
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

func TestSevenDaysInQuarters(t *testing.T) {
	f := newAdoptFixture(t)
	// A quarter that ended, and that no other test uses.
	sample := func(at string, cpu float64, usedMB int64) {
		f.exec(`INSERT INTO metric_samples (organization_id, node_id, name, value, ts)
			SELECT $1::uuid, $2::uuid, s.name, s.value, date_bin('1 hour', NOW(), 'epoch') - $3::interval
			FROM (VALUES ('node_cpu_usage_percent', $4::float8), ('node_memory_free_mb', 8192 - $5::float8)) s (name, value)`, f.org, f.node, at, cpu, usedMB)
		f.exec(`INSERT INTO usage_samples (organization_id, node_id, workload_id, cpu_percent, memory_bytes, memory_limit_bytes, ts)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, date_bin('1 hour', NOW(), 'epoch') - $7::interval)`,
			f.org, f.node, f.workload, cpu, usedMB<<20, 64<<20, at)
	}
	sample("59 minutes", 10, 20)
	sample("58 minutes", 20, 30)
	sample("57 minutes", 90, 61)
	sample("10 minutes", 5, 10)
	quarters := func() (out []string) {
		t.Helper()
		rows, err := f.admin.Query(f.ctx, `SELECT format('%s %s %s %s %s %s', kind, samples, cpu_avg, cpu_max, memory_avg >> 20, memory_max >> 20)
			FROM usage_quarters WHERE organization_id = $1::uuid ORDER BY kind, at`, f.org)
		f.must(err)
		out, err = pgx.CollectRows(rows, pgx.RowTo[string])
		f.must(err)
		return out
	}
	// What other tests saved decides where this one starts.
	f.exec(`DELETE FROM usage_quarters`)
	want := []string{"app 3 40 90 37 61", "app 1 5 5 10 10", "node 3 40 90 37 61", "node 1 5 5 10 10"}
	for range 2 {
		f.must(db.SaveUsageQuarters(f.ctx, f.admin))
		if got := quarters(); !slices.Equal(got, want) {
			t.Fatalf("the quarters: %q, want %q", got, want)
		}
	}

	// Seven days stay, and not eight. The highest of the week was six days ago.
	f.exec(`INSERT INTO usage_quarters SELECT organization_id, kind, resource_id, 0, at - days * INTERVAL '1 day', samples, 50, 103 - days, cpu_max_at - days * INTERVAL '1 day',
		memory_avg, memory_max, memory_max_at, memory_limit FROM usage_quarters, unnest(ARRAY[6, 8]) days WHERE organization_id = $1::uuid AND samples = 3`, f.org)
	f.exec(`DELETE FROM usage_quarters WHERE at > NOW() - INTERVAL '1 day'`)
	f.must(db.SaveUsageQuarters(f.ctx, f.admin))
	want = []string{"app 3 50 97 37 61", "app 3 40 90 37 61", "app 1 5 5 10 10", "node 3 50 97 37 61", "node 3 40 90 37 61", "node 1 5 5 10 10"}
	if got := quarters(); !slices.Equal(got, want) {
		t.Fatalf("after seven days: %q, want %q", got, want)
	}
	// The quarter that has not ended comes from the samples.
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.node, []db.ObservedUsage{{ReplicaID: f.replica, CPUPercent: 1, MemoryBytes: 1 << 20, MemoryLimitBytes: 128 << 20}}))
	f.exec(`INSERT INTO metric_samples (organization_id, node_id, name, value) VALUES
		($1::uuid, $2::uuid, 'node_cpu_usage_percent', 2), ($1::uuid, $2::uuid, 'node_memory_free_mb', 8191)`, f.org, f.node)

	page := func(org, period string) db.MetricsPage {
		t.Helper()
		page, err := db.GetMetricsPage(f.ctx, f.app, org, db.ParseMetricsPeriod(period))
		f.must(err)
		return page
	}
	week := page(f.org, "week")
	node := week.Nodes[0]
	if week.Step != 3600 || len(node.Points) < 3 || node.CPUPeak.Value != 97 || node.MemoryPeak.Value != 61 {
		t.Fatalf("seven days: %+v, peaks %+v %+v", week, node.CPUPeak, node.MemoryPeak)
	}
	if len(week.Apps) != 1 || week.Apps[0].Name != "web" || week.Apps[0].Project != "adopt" || week.Apps[0].Memory != 61<<20 || week.Apps[0].MemoryLimit != 128<<20 || week.Apps[0].CPU != 97 {
		t.Fatalf("the apps: %+v", week.Apps)
	}
	day := page(f.org, "day")
	points := day.Nodes[0].Points
	if day.Step != 900 || len(points) != 3 || points[0].CPU != 40 || points[0].MemoryFreeMB != 8192-37 || points[2].CPU != 2 || points[2].MemoryFreeMB != 8191 || day.Nodes[0].CPUPeak.Value != 90 {
		t.Fatalf("one day: %+v", points)
	}
	stranger, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if other := page(stranger, "week"); len(other.Nodes) != 0 || len(other.Apps) != 0 {
		t.Fatalf("another organization sees %+v", other)
	}
	f.exec(`DELETE FROM usage_quarters WHERE organization_id = $1::uuid`, f.org)
}

// The summary is of all the organizations together: a node that sends nonsense must not stop it.
func TestANodeCannotStopTheSummary(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`INSERT INTO metric_samples (organization_id, node_id, name, value, ts)
		SELECT $1::uuid, $2::uuid, name, value, date_bin('1 hour', NOW(), 'epoch') - INTERVAL '30 minutes'
		FROM unnest(ARRAY['node_cpu_usage_percent', 'node_memory_free_mb']) name, unnest(ARRAY['NaN', 'Infinity', '-Infinity', '1e300', '1e-300', '-5', '9223372036854775807']::float8[]) value`, f.org, f.node)
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.node, []db.ObservedUsage{{ReplicaID: f.replica, CPUPercent: 1e300, MemoryBytes: math.MaxInt64, MemoryLimitBytes: math.MaxInt64}}))
	f.exec(`UPDATE usage_samples SET ts = date_bin('1 hour', NOW(), 'epoch') - INTERVAL '30 minutes' WHERE organization_id = $1::uuid`, f.org)
	f.exec(`DELETE FROM usage_quarters`)
	f.must(db.SaveUsageQuarters(f.ctx, f.admin))
	for _, period := range []string{"hour", "day", "week"} {
		page, err := db.GetMetricsPage(f.ctx, f.app, f.org, db.ParseMetricsPeriod(period))
		f.must(err)
		if period != "hour" && (len(page.Nodes[0].Points) != 1 || page.Nodes[0].CPUPeak.Value != 100 || page.Nodes[0].MemoryPeak.Value != 8192) {
			t.Fatalf("%s: %+v", period, page.Nodes[0])
		}
	}
	_, err := db.GetAppUsage(f.ctx, f.app, f.org, f.workload)
	f.must(err)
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
