package db_test

import (
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestNodesHadTimeToReport(t *testing.T) {
	for _, test := range []struct {
		stale     string
		listening time.Duration
		want      bool
	}{
		{"", 0, false}, {"", 30 * time.Second, false}, {"", 45 * time.Second, true},
		{"5", 10 * time.Second, false}, // the agents may still be waiting to retry
		{"120", 60 * time.Second, false}, {"120", 2 * time.Minute, true},
	} {
		t.Setenv("NORIX_NODE_STALE_SECS", test.stale)
		if got := db.NodesHadTimeToReport(test.listening); got != test.want {
			t.Errorf("stale %q, listening %s: %v", test.stale, test.listening, got)
		}
	}
}

// Every node that goes offline leaves one alert and one notification (#596).
func TestStaleNodeLeavesOneAlert(t *testing.T) {
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	_, err := f.admin.Exec(f.ctx, `INSERT INTO notification_channels (organization_id, project_id, name, kind, target_ciphertext, target_nonce, events)
		VALUES ($1::uuid, $2::uuid, 'ops', 'webhook', 'x', 'x', '["node.down"]')`, f.org, project)
	f.must(err)
	healthy := f.addNode("node-2")
	_, err = f.admin.Exec(f.ctx, `UPDATE nodes SET last_seen_at = NOW() - interval '2 minutes' WHERE id = $1::uuid`, f.node)
	f.must(err)
	_, err = f.admin.Exec(f.ctx, `UPDATE nodes SET last_seen_at = NOW() WHERE id = $1::uuid`, healthy)
	f.must(err)

	marked, err := db.MarkStaleNodes(f.ctx, f.app, f.org)
	f.must(err)
	if len(marked) != 1 || marked[0].ID != f.node {
		t.Fatalf("marked %+v, want only the silent node", marked)
	}
	again, err := db.MarkStaleNodes(f.ctx, f.app, f.org)
	f.must(err)
	var alerts, notifications int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM ops_alert_events WHERE kind = 'node.down' AND resource_id = $1`, f.node).Scan(&alerts))
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM notification_outbox WHERE organization_id = $1::uuid AND event_kind = 'node.down'`, f.org).Scan(&notifications))
	if len(again) != 0 || alerts != 1 || notifications != 1 {
		t.Fatalf("marked again %d, alerts %d, notifications %d", len(again), alerts, notifications)
	}
}
