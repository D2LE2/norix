package db_test

import (
	"errors"
	"math"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

const mb = int64(1) << 20

func TestUsageOfAnApp(t *testing.T) {
	f := newAdoptFixture(t)
	get := func(org string) db.Usage {
		t.Helper()
		usage, err := db.GetAppUsage(f.ctx, f.app, org, f.workload)
		f.must(err)
		return usage
	}
	count := func() (n int) {
		t.Helper()
		f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM usage_samples WHERE organization_id = $1::uuid`, f.org).Scan(&n))
		return n
	}
	sent := func(replica string, cpu float64, memory int64) db.ObservedUsage {
		return db.ObservedUsage{ReplicaID: replica, CPUPercent: cpu, MemoryBytes: memory * mb, MemoryLimitBytes: 64 * mb}
	}

	// An agent of a previous version: there is no data, and never a zero.
	usage := get(f.org)
	if usage.Now != nil || len(usage.Points) != 0 || usage.CPUPeak != nil || usage.Old == nil || usage.Old.Name != "node-1" {
		t.Fatalf("a node that does not measure: %+v", usage)
	}
	f.exec(`UPDATE nodes SET app_usage = TRUE WHERE id = $1::uuid`, f.node)
	if usage = get(f.org); usage.Old != nil || usage.Room == nil || usage.Room.Node != "node-1" || usage.Room.FreeMB != 8192-64 {
		t.Fatalf("a node that measures: %+v, room %+v", usage, usage.Room)
	}

	// What is not of this node, or is not a measure, does not enter. One container of two stays.
	other := f.addNode("node-2")
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, other, []db.ObservedUsage{sent(f.replica, 90, 60)}))
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.node, []db.ObservedUsage{
		sent("not an id", 1, 1), sent("", 1, 1), sent(f.workload, 1, 1), sent(f.replica, math.NaN(), 1), sent(f.replica, 1, -1),
		{ReplicaID: f.replica, DatabaseID: f.replica, MemoryBytes: 1},
	}))
	if n := count(); n != 0 {
		t.Fatalf("%d measures that are not of this node", n)
	}
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.node, []db.ObservedUsage{sent(f.replica, 400, 30), sent(f.replica, 10, 40)}))
	usage = get(f.org)
	if count() != 1 || len(usage.Points) != 1 || usage.Now == nil || usage.Now.CPU != 10 || usage.Now.Memory != 40*mb ||
		usage.Now.MemoryLimit != 64*mb || usage.Now.MemoryNode != "node-1" || usage.Now.NodeMemory != 8192*mb {
		t.Fatalf("one measure of one replica: %+v, now %+v", usage, usage.Now)
	}

	// An organization cannot read or write what is of another one.
	stranger, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if _, err := db.GetAppUsage(f.ctx, f.app, stranger, f.workload); !errors.Is(err, db.ErrUsageNotFound) {
		t.Fatalf("another organization: %v", err)
	}
	if _, err := db.GetAppUsage(f.ctx, f.app, f.org, "x"); !errors.Is(err, db.ErrUsageNotFound) {
		t.Fatalf("not an id: %v", err)
	}
	f.must(db.RecordAppUsage(f.ctx, f.app, stranger, f.node, []db.ObservedUsage{sent(f.replica, 1, 1)}))
	if n := count(); n != 1 {
		t.Fatalf("another organization wrote: %d", n)
	}

	// Each minute is the average of each replica, and of the one that uses most. The peak is the real one.
	f.exec(`DELETE FROM usage_samples WHERE organization_id = $1::uuid`, f.org)
	old := func(replica int, cpu float64, memory int64, seconds int) {
		f.exec(`INSERT INTO usage_samples (organization_id, node_id, workload_id, replica_index, cpu_percent, memory_bytes, memory_limit_bytes, ts)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, date_trunc('minute', NOW()) - make_interval(secs => $8))`,
			f.org, f.node, f.workload, replica, cpu, memory*mb, 64*mb, seconds)
	}
	old(0, 99, 60, 3*3600)
	old(0, 10, 20, 600)
	old(0, 30, 40, 590)
	old(1, 5, 50, 600)
	old(0, 12, 20, 60)
	old(1, 3, 58, 60)
	usage = get(f.org)
	if len(usage.Points) != 2 || usage.Points[0].CPU != 20 || usage.Points[0].Memory != 50*mb || usage.Points[1].At-usage.Points[0].At != 540 {
		t.Fatalf("the points: %+v", usage.Points)
	}
	if usage.CPUPeak.Value != 30 || usage.MemoryPeak.Value != float64(58*mb) || usage.Now.CPU != 12 || usage.Now.Memory != 58*mb {
		t.Fatalf("the peaks %+v %+v and now %+v", usage.CPUPeak, usage.MemoryPeak, usage.Now)
	}

	// What was long ago is not now.
	f.exec(`DELETE FROM usage_samples WHERE organization_id = $1::uuid AND ts > NOW() - INTERVAL '5 minutes'`, f.org)
	if usage = get(f.org); usage.Now != nil || len(usage.Points) != 1 {
		t.Fatalf("without a measure now: %+v", usage)
	}
	f.must(db.RetainUsageSamples(f.ctx, f.admin, db.MetricRetention))
	if n := count(); n != 3 {
		t.Fatalf("%d measures stay, want 3", n)
	}
}

func TestUsageOfADatabase(t *testing.T) {
	f := newAdoptFixture(t)
	var database string
	f.must(f.admin.QueryRow(f.ctx, `INSERT INTO managed_databases (organization_id, project_id, environment_id, engine, name, status, node_id)
		SELECT organization_id, project_id, environment_id, 'postgres', 'orders', 'ready', $2::uuid FROM workloads WHERE id = $1::uuid
		RETURNING id::text`, f.workload, f.node).Scan(&database))
	usage := []db.ObservedUsage{{DatabaseID: database, CPUPercent: 2, MemoryBytes: 90 * mb}}
	// Its copy on another node has the same id.
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.addNode("node-2"), usage))
	f.must(db.RecordAppUsage(f.ctx, f.app, f.org, f.node, usage))
	got, err := db.GetDatabaseUsage(f.ctx, f.app, f.org, database)
	f.must(err)
	if len(got.Points) != 1 || got.Now == nil || got.Now.Memory != 90*mb || got.Now.MemoryLimit != 0 || got.Now.MemoryNode != "node-1" || got.Room == nil || got.Room.Node != "node-1" {
		t.Fatalf("a database: %+v, now %+v", got, got.Now)
	}
	if _, err := db.GetDatabaseUsage(f.ctx, f.app, f.org, f.workload); !errors.Is(err, db.ErrUsageNotFound) {
		t.Fatalf("an app is not a database: %v", err)
	}
}
