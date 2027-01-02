package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// fakeDNS has the TXT records by their name.
type fakeDNS struct {
	records map[string][]string
	down    bool
	asked   []string
}

func (dns *fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	dns.asked = append(dns.asked, name)
	if dns.down {
		return nil, &net.DNSError{Err: "timeout", IsTimeout: true}
	}
	if found := dns.records[name]; found != nil {
		return found, nil
	}
	return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
}

func TestANewDomainProvesWhoseItIs(t *testing.T) {
	dns := &fakeDNS{records: map[string][]string{}}
	before := proofResolver
	proofResolver = dns
	t.Cleanup(func() { proofResolver = before })
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, admin := f.login(f.org, "admin")
	project, _ := f.project("shop")
	app := func(name string) string {
		t.Helper()
		created, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: project, Name: name, ImageOrSource: "nginx:1", Runtime: "container"}, db.AuditActor{})
		f.must(err)
		return created.ID
	}
	shop := app("shop")
	_, err := f.system.Exec(f.ctx, `UPDATE workloads SET host_port = 20001 WHERE id = $1::uuid`, shop)
	f.must(err)
	assign := func(hostname string) db.DomainRoute {
		t.Helper()
		route, err := db.AssignDomain(f.ctx, f.app, f.org, shop, hostname, "", db.AuditActor{})
		f.must(err)
		return route
	}
	// The ones that the proxy of a node gets.
	opens := func(hostname string) bool {
		t.Helper()
		plan, err := db.ForceDesiredEdgePlan(f.ctx, f.app, f.org, "00000000-0000-0000-0000-000000000000")
		f.must(err)
		for _, route := range plan.Routes {
			if route.Hostname == hostname {
				return true
			}
		}
		return false
	}
	setting := func(token, method, body string) (int, string) {
		request := httptest.NewRequest(method, "/", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		answer := httptest.NewRecorder()
		DomainProofHandler(f.app, f.system)(answer, request)
		return answer.Code, strings.TrimSpace(answer.Body.String())
	}
	type shown struct {
		Hostname string
		Proof    *proofCheck
	}
	look := func() map[string]*proofCheck {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Header.Set("Authorization", "Bearer "+owner)
		answer := httptest.NewRecorder()
		DomainsHandler(f.app, f.system)(answer, request)
		var page struct{ Domains []shown }
		if answer.Code != http.StatusOK || json.Unmarshal(answer.Body.Bytes(), &page) != nil {
			t.Fatalf("%d %s", answer.Code, answer.Body)
		}
		out := map[string]*proofCheck{}
		for _, domain := range page.Domains {
			out[domain.Hostname] = domain.Proof
		}
		return out
	}
	unique := strings.ReplaceAll(f.org, "-", "") + ".example.org" // the database is the same for all the tests

	if code, body := setting(admin, http.MethodGet, ""); code != http.StatusOK || body != `{"enabled":false}` {
		t.Fatalf("by default: %d %s", code, body)
	}
	if route := assign("before." + unique); route.Proof != nil || !opens("before."+unique) {
		t.Error("with the setting off, a domain waits")
	}
	if look(); len(dns.asked) != 0 {
		t.Errorf("with the setting off, it asks the DNS for %v", dns.asked)
	}
	if code, _ := setting(admin, http.MethodPut, `{"enabled":true}`); code != http.StatusForbidden {
		t.Errorf("an administrator changes it: %d", code)
	}
	if code, body := setting(owner, http.MethodPut, `{"enabled":true}`); code != http.StatusOK || body != `{"enabled":true}` {
		t.Fatalf("%d %s", code, body)
	}

	if !opens("before."+unique) || assign("before."+unique).Proof != nil {
		t.Error("one that opened does not any more")
	}
	if assign("app.localhost").Proof != nil {
		t.Error("a local name has no DNS to prove")
	}
	route := assign("shop." + unique)
	if route.Proof == nil || route.Proof.Name != "_norix.shop."+unique || !strings.HasPrefix(route.Proof.Value, "norix-verify=") || len(route.Proof.Value) < 30 || opens("shop."+unique) {
		t.Fatalf("a new domain: %+v", route.Proof)
	}
	if again := assign("shop." + unique); again.Proof == nil || *again.Proof != *route.Proof {
		t.Errorf("another code for the same domain: %+v", again.Proof)
	}
	record := route.Proof.Name + "."
	if got := look()["shop."+unique]; got == nil || got.State != "missing" || got.Value != route.Proof.Value {
		t.Errorf("without the code: %+v", got)
	}
	dns.records[record] = []string{"v=spf1 -all", "norix-verify=of-another-organization"}
	if got := look()["shop."+unique]; got == nil || got.State != "missing" || opens("shop."+unique) {
		t.Errorf("with the code of somebody else: %+v", got)
	}
	dns.down = true
	if got := look()["shop."+unique]; got == nil || got.State != "unknown" {
		t.Errorf("without an answer: %+v", got)
	}
	dns.down = false
	dns.records[record] = []string{"v=spf1 -all", route.Proof.Value}
	if got := look()["shop."+unique]; got != nil || !opens("shop."+unique) {
		t.Errorf("with the code: %+v", got)
	}
	// Once it was there, nothing closes it.
	delete(dns.records, record)
	dns.down = true
	if got := look()["shop."+unique]; got != nil || !opens("shop."+unique) {
		t.Errorf("a failure of the DNS closed it: %+v", got)
	}
	dns.down = false
	if assign("a.shop."+unique).Proof != nil || assign("*.shop."+unique).Proof != nil || !opens("a.shop."+unique) {
		t.Error("a name below one that is proved asks for a code")
	}
	if assign("malshop."+unique).Proof == nil {
		t.Error("a name that only ends like it does not ask for a code")
	}

	// A Compose app has no page for the code: saving it again is how to check.
	stack, err := db.CreateComposeStack(f.ctx, f.app, f.org, db.CreateComposeStackInput{ProjectID: project, Name: "todo", GitURL: "https://git.example.com/a.git", GitRef: "main", ComposePath: "compose.yml"}, db.AuditActor{})
	f.must(err)
	save := func(hostname string) error {
		_, err := db.UpdateComposeStackSpec(f.ctx, f.app, f.org, stack.ID, nil, map[string]string{"web": hostname}, nil, db.AuditActor{})
		return errors.Join(proveStackDomains(f.ctx, f.app, f.org, map[string]string{"web": hostname}), err)
	}
	_ = save("todo." + unique)
	proof, err := db.GetDomainProof(f.ctx, f.app, f.org, "todo."+unique)
	f.must(err)
	if err := save("todo." + unique); err == nil || proof == nil || !strings.Contains(err.Error(), proof.Value) || !strings.Contains(err.Error(), proof.Name) {
		t.Errorf("a Compose app without the code: %v", err)
	}
	dns.records[proof.Name+"."] = []string{proof.Value}
	_ = save("todo." + unique)
	f.must(save("todo." + unique))

	// Off again: what waits opens.
	waiting := assign("last." + unique)
	if waiting.Proof == nil || opens("last."+unique) {
		t.Fatal("it does not wait")
	}
	if code, _ := setting(owner, http.MethodPut, `{"enabled":false}`); code != http.StatusOK || !opens("last."+unique) {
		t.Error("with the setting off, one still waits")
	}
}

func TestThePortOfASandboxProvesItsName(t *testing.T) {
	dns := &fakeDNS{records: map[string][]string{}}
	before := proofResolver
	proofResolver = dns
	t.Cleanup(func() { proofResolver = before })
	f := newAPIFixture(t)
	user, _ := f.login(f.org, "owner")
	project, _ := f.project("lab")
	f.must(db.SetDomainProof(f.ctx, f.app, f.org, true, db.AuditActor{}))
	var node, sandbox string
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, sandbox_tiers, sandbox_network)
		VALUES ($1::uuid, 'one', decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, '{container}', TRUE) RETURNING id::text`, f.org).Scan(&node))
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, tier)
		VALUES ($1::uuid, $2::uuid, 'lab', 'blank', 'running', 3600, 1, 64, 'restricted', NOW() + INTERVAL '1 hour', $3::uuid, 'container') RETURNING id::text`, f.org, project, node).Scan(&sandbox))
	ctx := contextWithSession(f.ctx, auth.SessionIdentity{OrganizationID: f.org, Email: user, Role: "owner"})
	service := NewSandboxService(f.app)
	name := "demo." + strings.ReplaceAll(f.org, "-", "") + ".example.org"

	_, err := db.ChangeSandboxPorts(f.ctx, f.app, f.org, sandbox, func([]db.SandboxPort) ([]db.SandboxPort, error) {
		return []db.SandboxPort{{Port: 80, Access: "token", Domain: name, TokenHash: "x"}}, nil
	})
	f.must(err)
	found, err := service.GetSandbox(ctx, &paasv1.GetSandboxRequest{Id: sandbox})
	f.must(err)
	opened := found.Sandbox.Ports[0]
	if opened.ProofName != "_norix."+name || opened.ProofValue == "" {
		t.Fatalf("a port that waits: %+v", opened)
	}
	visited := func() bool {
		_, _, err := db.SandboxOfDomain(f.ctx, f.system, name)
		return err == nil
	}
	check := func() *paasv1.CheckSandboxPortResponse {
		t.Helper()
		got, err := service.CheckSandboxPort(ctx, &paasv1.CheckSandboxPortRequest{Id: sandbox, Port: 80})
		f.must(err)
		return got
	}
	if got := check(); visited() || got.Port.ProofValue != opened.ProofValue || got.Port.Token != "" || got.DnsFailed {
		t.Errorf("without the code, it opens or has a certificate: %+v", got)
	}
	dns.down = true
	if got := check(); !got.DnsFailed || visited() {
		t.Errorf("without an answer: %+v", got)
	}
	dns.down = false
	dns.records["_norix."+name+"."] = []string{opened.ProofValue}
	got := check()
	if got.Port.ProofName != "" || got.Port.Token == "" || !visited() {
		t.Errorf("with the code: %+v", got.Port)
	}
	if again := check(); again.Port.Token != "" {
		t.Error("looking at it again changes its token")
	}
}
