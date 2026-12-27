package db_test

import (
	"reflect"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The panel says that an app is limited only after its node confirms it (#645).
func TestInternetLimitOfAnApp(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.addNode("node-2")
	set := func(mode string, addresses ...string) error {
		_, err := db.UpsertEgressPolicy(f.ctx, f.app, f.org, f.workload, mode, addresses, db.AuditActor{})
		return err
	}
	limits := func(node string) []db.EgressLimit {
		t.Helper()
		plan, err := db.GetDesiredNetworkPlan(f.ctx, f.app, f.org, node)
		f.must(err)
		return plan.EgressLimits
	}
	state := func(want, message string) {
		t.Helper()
		items, err := db.ListEgressPolicies(f.ctx, f.app, f.org)
		f.must(err)
		if len(items) != 1 || items[0].State != want || items[0].Message != message {
			t.Fatalf("policies: %+v; want %s %q", items, want, message)
		}
	}
	report := func(status, message string) {
		t.Helper()
		plan, err := db.GetDesiredNetworkPlan(f.ctx, f.app, f.org, f.node)
		f.must(err)
		f.must(db.ApplyObservedNetwork(f.ctx, f.app, f.org, f.node, db.ObservedNetwork{
			Generation: plan.Generation, Status: "ready", EgressStatus: status, EgressMessage: message,
		}))
	}

	f.must(set("deny"))
	state("applying", "")
	got := limits(f.node)
	if len(got) != 1 || got[0].WorkloadID != f.workload || got[0].ProjectID == "" || len(got[0].Allowed) != 0 {
		t.Fatalf("limits of the node: %+v", got)
	}
	if other := limits(second); len(other) != 1 || other[0].ProjectID != "" {
		t.Fatalf("an old copy on another node must keep the limit: %+v", other)
	}
	report("", "")
	state("old_agent", "")
	report("failed", "nft is not installed on this node")
	state("failed", f.nodeName(f.node)+": nft is not installed on this node")
	report("active", "")
	state("active", "")

	f.must(set("allowlist", "1.1.1.1", "10.1.0.0/8", "1.1.1.1/32"))
	state("applying", "")
	if got := limits(f.node)[0].Allowed; !reflect.DeepEqual(got, []string{"1.1.1.1", "10.0.0.0/8"}) {
		t.Fatalf("allowed: %v", got)
	}
	for _, bad := range [][]string{nil, {"example.com"}, {"1.1.1.1\nflush ruleset"}} {
		if set("allowlist", bad...) == nil {
			t.Fatalf("saved %q", bad)
		}
	}
	_, err := f.admin.Exec(f.ctx, `UPDATE workloads SET runtime = 'microvm' WHERE id = $1::uuid`, f.workload)
	f.must(err)
	if set("deny") == nil {
		t.Fatal("a micro-VM is not limited, so it must not look limited")
	}
	f.must(set("allow"))
	state("off", "")
	if got := limits(f.node); len(got) != 0 {
		t.Fatalf("limits after the change: %+v", got)
	}
}

func TestAnotherOrganizationCannotLimitTheApp(t *testing.T) {
	f, other := newAdoptFixture(t), newAdoptFixture(t)
	if _, err := db.UpsertEgressPolicy(f.ctx, other.app, other.org, f.workload, "deny", nil, db.AuditActor{}); err == nil {
		t.Fatal("limited an app of another organization")
	}
}

func (f *adoptFixture) nodeName(node string) (name string) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `SELECT name FROM nodes WHERE id = $1::uuid`, node).Scan(&name))
	return name
}
