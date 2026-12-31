package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestAuditPageSaysNamesAndStaysInItsOrganization(t *testing.T) {
	f := newAdoptFixture(t)
	last, more, err := db.ListAuditPage(f.ctx, f.app, f.org, 0)
	f.must(err)
	if more || len(last) != 4 || last[2].Action != "workload.created" || last[2].ResourceName != "web" || last[2].ActorEmail != "owner@example.com" || last[2].ActorName == "" {
		t.Fatalf("%v %+v", more, last)
	}
	f.exec(`INSERT INTO audit_events (organization_id, action, resource_type, resource_id, created_at)
		SELECT $1::uuid, 'edge.active', 'edge', n::text, NOW() + n * INTERVAL '1 second' FROM generate_series(1, 60) n`, f.org)
	page, more, err := db.ListAuditPage(f.ctx, f.app, f.org, 0)
	f.must(err)
	if !more || len(page) != 50 || page[0].ResourceID != "60" || page[49].ResourceID != "11" {
		t.Fatalf("%v %d %+v", more, len(page), page)
	}
	next, more, err := db.ListAuditPage(f.ctx, f.app, f.org, page[49].ID)
	f.must(err)
	if more || next[0].ResourceID != "10" || len(next) != 10+len(last) || next[10] != last[0] {
		t.Fatalf("%v %+v", more, next)
	}
	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if found, _, err := db.ListAuditPage(f.ctx, f.app, other, page[0].ID); err != nil || len(found) != 0 {
		t.Fatalf("another organization sees %+v %v", found, err)
	}
}
