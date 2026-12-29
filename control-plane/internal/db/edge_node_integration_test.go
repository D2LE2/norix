package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) noProxy(node string) {
	f.t.Helper()
	f.must(db.ApplyObservedEdge(f.ctx, f.app, f.org, db.ObservedEdge{
		NodeID: node, Status: "failed", Message: "caddy admin unreachable at http://127.0.0.1:2019: refused",
	}, db.AuditActor{}))
}

func (f *adoptFixture) domainState(id string) (status, lastError string) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `SELECT status, last_error FROM domain_routes WHERE id = $1::uuid`, id).Scan(&status, &lastError))
	return status, lastError
}

func (f *adoptFixture) serves(node string) (upstreams int) {
	f.t.Helper()
	plan, err := db.ForceDesiredEdgePlan(f.ctx, f.app, f.org, node)
	f.must(err)
	for _, route := range plan.Routes {
		if route.Action == "upsert" {
			upstreams += len(route.Upstreams)
		}
	}
	return upstreams
}

// A server without a proxy says nothing about the domains of the others (#593).
func TestDomainOfAnotherServerKeepsWorking(t *testing.T) {
	f := newAdoptFixture(t)
	id := f.domain()
	f.noProxy(f.addNode("node-2"))
	if status, lastError := f.domainState(id); status != "active" || lastError != "" {
		t.Fatalf("status %q, error %q", status, lastError)
	}
}

func TestDomainSaysThatItsServerHasNoProxy(t *testing.T) {
	f := newAdoptFixture(t)
	id := f.domain()
	f.noProxy(f.node)
	if status, lastError := f.domainState(id); status != "failed" || lastError != db.NoProxyError+"node-1" {
		t.Fatalf("status %q, error %q", status, lastError)
	}
	if f.serves(f.node) != 1 {
		t.Fatal("the server has to try again: someone may start the proxy")
	}
	f.must(db.ApplyObservedEdge(f.ctx, f.app, f.org, db.ObservedEdge{
		NodeID: f.node, Status: "active", RouteStatuses: map[string]string{id: "active"},
	}, db.AuditActor{}))
	if status, lastError := f.domainState(id); status != "active" || lastError != "" {
		t.Fatalf("after starting the proxy: status %q, error %q", status, lastError)
	}

	// Nothing serves the name, so removing it does not wait for the proxy.
	f.must(db.UnassignDomain(f.ctx, f.app, f.org, id, db.AuditActor{}))
	f.noProxy(f.node)
	var left int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM domain_routes WHERE id = $1::uuid`, id).Scan(&left))
	if left != 0 {
		t.Fatal("the domain never goes away")
	}
}

func TestDomainGoesToTheServerWithAProxy(t *testing.T) {
	f := newAdoptFixture(t)
	second := f.addNode("node-2")
	id := f.domain()
	f.exec(`UPDATE workloads SET replica_count = 2 WHERE id = $1::uuid`, f.workload)
	f.deploy()
	f.ack("running", "c1")
	f.exec(`UPDATE workload_replicas SET assigned_node_id = $2::uuid, status = 'running', ready = TRUE, container_id = 'c2', host_port = 24999
		WHERE workload_id = $1::uuid AND replica_index = 1`, f.workload, second)
	if f.serves(f.node) != 1 || f.serves(second) != 0 {
		t.Fatal("the domain has to stay on the server of the first replica")
	}
	f.noProxy(f.node)
	if status, _ := f.domainState(id); status != "pending" {
		t.Fatalf("status %q, want the other server to publish it", status)
	}
	if f.serves(f.node) != 0 || f.serves(second) != 1 {
		t.Fatal("the domain has to go to the server that has a proxy")
	}
	// Without any proxy, the domain goes back to the first server, which says why it does not work.
	f.noProxy(second)
	f.noProxy(f.node)
	if status, lastError := f.domainState(id); status != "failed" || lastError != db.NoProxyError+"node-1" {
		t.Fatalf("no server has a proxy: status %q, error %q", status, lastError)
	}
}
