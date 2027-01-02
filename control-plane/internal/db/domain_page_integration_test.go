package db_test

import (
	"errors"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestDomainPage(t *testing.T) {
	f := newAdoptFixture(t)
	id := f.domain()
	list := func(org, id string) []db.DomainPage {
		t.Helper()
		got, err := db.ListDomainPages(f.ctx, f.app, org, id)
		f.must(err)
		return got
	}
	got := list(f.org, "")
	if len(got) != 1 || got[0].ID != id || got[0].AppName != "web" || got[0].AppID != f.workload || got[0].Node != "node-1" || got[0].NoProxy {
		t.Fatalf("one domain: %+v", got)
	}
	f.noProxy(f.node)
	if got = list(f.org, id); len(got) != 1 || !got[0].NoProxy {
		t.Fatalf("without a proxy: %+v", got)
	}
	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if len(list(other, "")) != 0 || len(list(other, id)) != 0 || len(list(f.org, "nothing")) != 0 {
		t.Fatal("only the domains of the organization")
	}
}

func TestDomainNameIsValid(t *testing.T) {
	f := newAdoptFixture(t)
	for _, name := range []string{"a b.example.com", "example.com/path", "-a.example.com", "a..example.com", "example.com:80", "año.example.com"} {
		if _, err := db.AssignDomain(f.ctx, f.app, f.org, f.workload, name, "", db.AuditActor{}); !errors.Is(err, db.ErrInvalidHostname) {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"https://Shop.example.com/", "app.localhost", "*.wild.example.com", "xn--ao-zja.example.com", "192.0.2.1"} {
		if _, err := db.AssignDomain(f.ctx, f.app, f.org, f.workload, name, "", db.AuditActor{}); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}
