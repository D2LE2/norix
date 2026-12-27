package db_test

import (
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// From adding a domain to removing it, with the answers of the proxy (#346).
func TestDomainFromAssignToUnassign(t *testing.T) {
	f := newAdoptFixture(t)
	assign := func(name string) string {
		t.Helper()
		route, err := db.AssignDomain(f.ctx, f.app, f.org, f.workload, name, "", db.AuditActor{})
		f.must(err)
		if route.Status != "pending" {
			t.Fatalf("%s starts as %q", name, route.Status)
		}
		return route.ID
	}
	// state is what the lists of the panel and the CLI show.
	state := func() string {
		t.Helper()
		routes, err := db.ListDomains(f.ctx, f.app, f.org, "")
		f.must(err)
		var out []string
		for _, route := range routes {
			out = append(out, route.Hostname+" "+route.Status)
		}
		return strings.Join(out, ", ")
	}
	want := func(step, expected string) {
		t.Helper()
		if got := state(); got != expected {
			t.Fatalf("%s: %q, want %q", step, got, expected)
		}
	}
	plan := func() map[string]string {
		t.Helper()
		plan, err := db.GetDesiredEdgePlan(f.ctx, f.app, f.org, f.node)
		f.must(err)
		actions := map[string]string{}
		for _, route := range plan.Routes {
			actions[route.Hostname] = route.Action + " " + route.TLSMode
		}
		return actions
	}
	appDomain := func() (name string) {
		t.Helper()
		f.must(f.admin.QueryRow(f.ctx, `SELECT COALESCE(domain, '') FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&name))
		return name
	}

	shop := assign("https://Shop.example.com/")
	other := assign("shop.localhost")
	if got := plan(); got["shop.example.com"] != "upsert acme" || got["shop.localhost"] != "upsert internal" {
		t.Fatalf("plan = %v", got)
	}
	want("sent to the proxy", "shop.example.com provisioning, shop.localhost provisioning")
	f.edge(shop, "active")
	want("one answers", "shop.example.com active, shop.localhost provisioning")
	f.edge(other, "failed")
	want("the other fails", "shop.example.com active, shop.localhost failed")
	f.edge(other, "active")
	if got := plan(); len(got) != 0 {
		t.Fatalf("nothing changed and the proxy has work: %v", got)
	}

	f.must(db.UnassignDomain(f.ctx, f.app, f.org, other, db.AuditActor{}))
	f.must(db.UnassignDomain(f.ctx, f.app, f.org, other, db.AuditActor{}))
	if got := appDomain(); got != "shop.example.com" {
		t.Fatalf("the app says that its domain is %q", got)
	}
	if got := plan(); got["shop.localhost"] != "delete internal" || got["shop.example.com"] != "upsert acme" {
		t.Fatalf("plan = %v", got)
	}
	// A late answer of the proxy does not bring the domain back.
	f.edge(other, "active")
	want("waiting for the proxy", "shop.example.com active, shop.localhost deleting")
	f.edge(other, "deleted")
	want("removed", "shop.example.com active")
	if err := db.UnassignDomain(f.ctx, f.app, f.org, other, db.AuditActor{}); err == nil || err.Error() != "domain not found" {
		t.Fatalf("removing it again: %v", err)
	}
	if got := plan(); len(got) != 0 {
		t.Fatalf("plan after removing it: %v", got)
	}
	f.must(db.UnassignDomain(f.ctx, f.app, f.org, shop, db.AuditActor{}))
	if got := appDomain(); got != "" {
		t.Fatalf("the app still says that its domain is %q", got)
	}
}
