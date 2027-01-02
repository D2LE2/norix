package db_test

import (
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxHolds(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().Format("150405.000000")
	org, owner := seedTenant(t, ctx, pools.admin, "Holds", "holds-"+stamp+"@example.com")
	other, _ := seedTenant(t, ctx, pools.admin, "Other", "other-holds-"+stamp+"@example.com")
	insert := func(sql string, args ...any) (id string) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	project := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'lab') RETURNING id::text`, org)
	node := insert(`INSERT INTO nodes (organization_id, name, token_hash, sandbox_holds) VALUES ($1::uuid, 'one', decode(md5(random()::text), 'hex'), TRUE) RETURNING id::text`, org)
	sandbox := insert(`INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, tier, credentials)
		VALUES ($1::uuid, $2::uuid, 'lab', 'blank', 'running', 3600, 1, 64, 'restricted', NOW() + INTERVAL '1 hour', $3::uuid, 'gvisor', '[{"host":"api.example.com","header":"X","allow":[]}]') RETURNING id::text`, org, project, node)
	boss := db.AuditActor{UserID: owner, Email: "boss@example.com"}
	ask := func(kind, what string) db.SandboxHold {
		t.Helper()
		hold, err := db.AskSandboxHold(ctx, pools.app, org, db.HoldAsk{SandboxID: sandbox, NodeID: node, Kind: kind, What: what})
		must(err)
		return hold
	}
	answer := func(hold db.SandboxHold, yes, token bool) error {
		_, err := db.AnswerSandboxHold(ctx, pools.app, org, hold.ID, yes, 0, token, boss)
		return err
	}
	wanted := func() db.WantedSandbox {
		t.Helper()
		all, err := db.WantedSandboxes(ctx, pools.app, org, node)
		must(err)
		if len(all) != 1 {
			t.Fatalf("the list of the node: %+v", all)
		}
		return all[0]
	}
	if got := ask("address", "a.example.com"); got.State != "none" {
		t.Errorf("without rules: %+v", got)
	}
	rules := &db.HoldRules{Addresses: []string{"*.example.com:443", "wide.test"}, Credentials: []string{"https://api.example.com:8443"}, Commands: []string{"git push", "rm  -rf *"}}
	saved, err := db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{Holds: rules}, false, boss)
	must(err)
	if saved.Holds.Credentials[0] != "api.example.com" || saved.Holds.Commands[1] != "rm -rf *" {
		t.Errorf("saved: %+v", saved.Holds)
	}
	// Who does not know these rules does not delete them, and they alone are a policy.
	_, err = db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{Isolation: "require-gvisor"}, false, boss)
	must(err)
	if all, _ := db.ListSandboxPolicies(ctx, pools.app, org); len(all) != 1 || len(all[0].Holds.Commands) != 2 {
		t.Fatalf("after a change of something else: %+v", all)
	}
	for _, bad := range []db.HoldRules{{Addresses: []string{"10.0.0.1:80"}}, {Addresses: []string{"203.0.113.0/24"}}, {Credentials: []string{"x"}}, {Commands: []string{" * "}}} {
		if _, err := db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{Holds: &bad}, false, boss); err == nil {
			t.Errorf("a rule that means nothing: %+v", bad)
		}
	}

	// A program with an access token can ask for more questions, and not for fewer.
	more := &db.HoldRules{Addresses: append([]string{"more.test"}, rules.Addresses...), Credentials: rules.Credentials, Commands: rules.Commands}
	_, err = db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{Isolation: "require-gvisor", Holds: more}, true, boss)
	must(err)
	if _, err := db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{Holds: rules}, true, boss); err == nil || !strings.Contains(err.Error(), "an access token cannot") {
		t.Errorf("a token takes away a question: %v", err)
	}
	_, err = db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{Isolation: "require-gvisor", Holds: rules}, false, boss)
	must(err)

	// An address: one question, and the yes opens that name and nothing else.
	if got := wanted(); len(got.HoldAddresses) != 2 || len(got.EgressAllow) != 0 || !got.Credentials[0].Hold {
		t.Errorf("before: %+v", got)
	}
	first := ask("address", "a.example.com")
	if again := ask("address", "a.example.com"); first.State != "pending" || again.ID != first.ID {
		t.Errorf("twice: %+v %+v", first, again)
	}
	if got := ask("address", "example.net"); got.State != "none" {
		t.Errorf("a name without a rule: %+v", got)
	}
	if _, err := db.AnswerSandboxHold(ctx, pools.app, other, first.ID, true, 0, false, boss); err == nil {
		t.Error("another organization answered")
	}
	if _, err := db.AskSandboxHold(ctx, pools.app, org, db.HoldAsk{SandboxID: sandbox, NodeID: other, Kind: "address", What: "a.example.com"}); err == nil {
		t.Error("another node asked")
	}
	must(answer(first, true, false))
	if got := ask("address", "a.example.com"); got.State != "approved" {
		t.Errorf("after the yes: %+v", got)
	}
	if got := wanted().EgressAllow; len(got) != 1 || got[0] != "a.example.com:443" {
		t.Errorf("open: %v", got)
	}
	if err := answer(first, false, false); err == nil {
		t.Error("it was answered twice")
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_holds SET until = NOW() WHERE id = $1::uuid`, first.ID)
	must(err)
	if got := wanted().EgressAllow; len(got) != 0 {
		t.Errorf("after its time: %v", got)
	}

	// A no stays for a while. Who does not answer says no.
	no := ask("credential", "api.example.com")
	must(answer(no, false, true))
	if got := ask("credential", "api.example.com"); got.State != "denied" || got.AnsweredBy != boss.Email {
		t.Errorf("after the no: %+v", got)
	}
	old := ask("address", "b.example.com")
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_holds SET until = NOW() WHERE id = $1::uuid`, old.ID)
	must(err)
	if err := answer(old, true, false); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("a late yes: %v", err)
	}
	if got := wanted().EgressAllow; len(got) != 0 {
		t.Errorf("a late yes opened %v", got)
	}

	// A command: with all that it has, once, and not from a token.
	command := func(more string) db.SandboxHold {
		t.Helper()
		hold, err := db.AskSandboxHold(ctx, pools.app, org, db.HoldAsk{SandboxID: sandbox, Kind: "command", What: "sh -c git  push --token s3cret", Mark: more, Actor: boss})
		must(err)
		return hold
	}
	push := command("one")
	if err := answer(push, true, true); err == nil {
		t.Error("a token accepted its own command")
	}
	must(answer(push, true, false))
	if got := command("two"); got.State != "pending" {
		t.Errorf("the yes was good for another input: %+v", got)
	}
	if got := command("one"); got.State != "approved" {
		t.Errorf("after the yes: %+v", got)
	}
	if got := command("one"); got.State != "pending" {
		t.Errorf("the yes was good twice: %+v", got)
	}
	// Outside goes the rule, and not a command that can have a password.
	var leaks int
	must(pools.admin.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events a WHERE organization_id = $1::uuid AND a::text LIKE '%s3cret%'`, org).Scan(&leaks))
	if leaks != 0 {
		t.Error("the command is in the audit log")
	}
	for i := range 25 {
		_, err = db.AskSandboxHold(ctx, pools.app, org, db.HoldAsk{SandboxID: sandbox, Kind: "address", What: strings.Repeat("x", i+1) + ".example.com"})
	}
	if err == nil {
		t.Error("a sandbox can ask without end")
	}

	// An agent from before this does not get a key that has to wait.
	_, err = pools.admin.Exec(ctx, `UPDATE nodes SET sandbox_holds = FALSE WHERE id = $1::uuid`, node)
	must(err)
	if got := wanted().Credentials; len(got) != 0 {
		t.Errorf("for an old agent: %+v", got)
	}
	if ids, err := db.NodesWithSandboxes(ctx, pools.app, other); err != nil || len(ids) != 0 {
		t.Errorf("the nodes of another organization: %v %v", ids, err)
	}
	if all, err := db.ListSandboxHolds(ctx, pools.app, other, "", false); err != nil || len(all) != 0 {
		t.Errorf("what another organization asks: %v %v", all, err)
	}
}
