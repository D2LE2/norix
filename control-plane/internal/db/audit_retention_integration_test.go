package db_test

import (
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestAuditRetention(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Audit", "audit-days-"+stamp+"@example.com")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	add := func(action string, days int, position any) (id int64) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, `INSERT INTO audit_events (organization_id, action, resource_type, created_at, position) VALUES ($1::uuid, $2, 'test', NOW() - make_interval(days => $3), $4) RETURNING id`, org, action, days, position).Scan(&id))
		return id
	}
	left := func() (actions []string) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, `SELECT COALESCE(array_agg(action ORDER BY id), '{}') FROM audit_events WHERE organization_id = $1::uuid`, org).Scan(&actions))
		return actions
	}
	first := add("old", 100, nil)
	add("sent", 100, 900000001)
	add("waits", 100, 900000005)
	add("without a place", 100, nil)
	add("new", 10, nil)
	_, err := pools.admin.Exec(ctx, `INSERT INTO audit_sinks (organization_id, name, kind, config_ciphertext, config_nonce, target_hint, first_event, cursor) VALUES ($1::uuid, 'siem', 'webhook', 'x', 'x', 'x', $2, 900000003)`, org, first)
	must(err)

	t.Setenv("NORIX_AUDIT_RETENTION_DAYS", "")
	if _, err := db.PruneAuditEvents(ctx, pools.admin, db.AuditDays()); err != nil || len(left()) != 5 {
		t.Errorf("by default nothing is deleted: %v %v", left(), err)
	}
	t.Setenv("NORIX_AUDIT_RETENTION_DAYS", "1")
	if db.AuditDays() != 30 {
		t.Errorf("the least is 30 days, and not %d", db.AuditDays())
	}
	if _, err := db.PruneAuditEvents(ctx, pools.admin, db.AuditDays()); err != nil {
		t.Fatal(err)
	}
	if got := left(); len(got) != 3 || got[0] != "waits" || got[1] != "without a place" || got[2] != "new" {
		t.Errorf("left: %v", got)
	}
	if _, err := pools.app.Exec(ctx, `DELETE FROM audit_events`); err == nil {
		t.Error("the role of the panel can delete the audit log")
	}
}
