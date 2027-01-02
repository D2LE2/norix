package db_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxPolicies(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().Format("150405.000000")
	org, owner := seedTenant(t, ctx, pools.admin, "Rules", "rules-"+stamp+"@example.com")
	stranger, _ := seedTenant(t, ctx, pools.admin, "Stranger", "stranger-rules-"+stamp+"@example.com")
	project := func(name string) (id string) {
		must(pools.admin.QueryRow(ctx, `INSERT INTO projects (organization_id, name) VALUES ($1::uuid, $2) RETURNING id::text`, org, name).Scan(&id))
		return id
	}
	shop, lab := project("shop"), project("lab")
	ana, boss := db.AuditActor{UserID: owner, Email: "ana@example.com"}, db.AuditActor{UserID: owner, Email: "boss@example.com"}
	check := func(ask db.SandboxAsk) string {
		t.Helper()
		err := db.CheckSandboxPolicy(ctx, pools.app, org, ask, ana)
		var problem *db.SandboxProblem
		if err == nil {
			return ""
		}
		if !errors.As(err, &problem) || problem.Reason != db.SandboxPolicyRefuses {
			t.Fatal(err)
		}
		return problem.Message
	}
	set := func(p db.SandboxPolicy) {
		t.Helper()
		_, err := db.SetSandboxPolicy(ctx, pools.app, org, p, false, boss)
		must(err)
	}
	loose := db.SandboxAsk{ProjectID: shop, Template: "image:evil/x", Isolation: "allow-container", EgressMode: "open"}
	if no := check(loose); no != "" {
		t.Errorf("without rules: %q", no)
	}
	set(db.SandboxPolicy{Isolation: "require-gvisor", Templates: []string{"python", "tools", "image:ghcr.io/acme/*"}, EgressMode: "restricted", EgressAllow: []string{"@python", "*.example.com", "10.1.2.3:80", "203.0.113.0/24"}})
	good := db.SandboxAsk{ProjectID: shop, Template: "tools@3", Isolation: "require-microvm", EgressMode: "restricted", EgressAllow: []string{"pypi.org:443", "api.example.com", "*.a.example.com:443", "203.0.113.7:22"}}
	for name, c := range map[string]struct {
		change func(*db.SandboxAsk)
		want   string
	}{
		"good":                  {func(*db.SandboxAsk) {}, ""},
		"deny is less":          {func(a *db.SandboxAsk) { a.EgressMode, a.EgressAllow = "deny", nil }, ""},
		"an image of ours":      {func(a *db.SandboxAsk) { a.Template = "image:ghcr.io/acme/app:1" }, ""},
		"another image":         {func(a *db.SandboxAsk) { a.Template = "image:ghcr.io/acmex/app" }, "templates"},
		"an image like a name":  {func(a *db.SandboxAsk) { a.Template = "image:python" }, "templates"},
		"another template":      {func(a *db.SandboxAsk) { a.Template = "node" }, "templates"},
		"less isolation":        {func(a *db.SandboxAsk) { a.Isolation = "best-available" }, "isolation"},
		"the whole internet":    {func(a *db.SandboxAsk) { a.EgressMode, a.EgressAllow = "open", nil }, "restricted at most"},
		"another port":          {func(a *db.SandboxAsk) { a.EgressAllow = []string{"pypi.org:22"} }, "pypi.org:22"},
		"all the ports":         {func(a *db.SandboxAsk) { a.EgressAllow = []string{"pypi.org"} }, "pypi.org"},
		"a name that ends like": {func(a *db.SandboxAsk) { a.EgressAllow = []string{"evilexample.com"} }, "evilexample.com"},
		"the name above":        {func(a *db.SandboxAsk) { a.EgressAllow = []string{"example.com"} }, "example.com"},
		"a larger range":        {func(a *db.SandboxAsk) { a.EgressAllow = []string{"203.0.0.0/16"} }, "203.0.0.0/16"},
	} {
		ask := good
		c.change(&ask)
		if no := check(ask); (no == "") != (c.want == "") || !strings.Contains(no, c.want) {
			t.Errorf("%s: %q", name, no)
		}
	}
	if least, err := db.LeastSandboxIsolation(ctx, pools.app, org, shop); err != nil || least != "require-gvisor" {
		t.Errorf("least isolation: %q %v", least, err)
	}

	// The one of a project is added to the one of the organization.
	set(db.SandboxPolicy{ProjectID: lab, Isolation: "require-microvm", Approvals: true})
	ask := good
	ask.ProjectID, ask.Isolation = lab, "require-gvisor"
	quiet := ask
	quiet.DoNotAsk = true
	if no := check(quiet); !strings.Contains(no, "nobody asked yet") {
		t.Errorf("without asking: %q", no)
	}
	if none, err := db.ListSandboxApprovals(ctx, pools.app, org); err != nil || len(none) != 0 {
		t.Errorf("a request that nobody made: %+v %v", none, err)
	}
	if no := check(ask); !strings.Contains(no, "require-microvm") || !strings.Contains(no, "An owner can accept it") {
		t.Errorf("in the project: %q", no)
	}
	if least, _ := db.LeastSandboxIsolation(ctx, pools.app, org, lab); least != "require-microvm" {
		t.Errorf("least isolation in the project: %q", least)
	}
	check(ask)
	all, err := db.ListSandboxApprovals(ctx, pools.app, org)
	must(err)
	if len(all) != 1 || all[0].State != "pending" || !strings.Contains(all[0].Wants, "tools@3, require-gvisor") {
		t.Fatalf("requests: %+v", all)
	}
	if err := db.AnswerSandboxApproval(ctx, pools.app, stranger, all[0].ID, true, boss); err == nil {
		t.Error("another organization answered")
	}
	must(db.AnswerSandboxApproval(ctx, pools.app, org, all[0].ID, false, boss))
	if no := check(ask); !strings.Contains(no, "an owner said no") {
		t.Errorf("after a no: %q", no)
	}
	must(db.AnswerSandboxApproval(ctx, pools.app, org, all[0].ID, true, boss))
	if no := check(ask); no != "" {
		t.Errorf("after a yes: %q", no)
	}
	if no := check(quiet); no != "" {
		t.Errorf("after a yes, without asking: %q", no)
	}
	more := ask
	more.EgressAllow = append(slices.Clone(ask.EgressAllow), "files.pythonhosted.org:443")
	if no := check(more); no == "" {
		t.Error("the yes was good for something else")
	}
	other := db.AuditActor{UserID: "22222222-2222-2222-2222-222222222222", Email: "eve@example.com"}
	if err := db.CheckSandboxPolicy(ctx, pools.app, org, ask, other); err == nil {
		t.Error("the yes was good for another person")
	}
	// What the organization does not leave to ask cannot be asked in a project that does.
	ask.Template = "node"
	if no := check(ask); strings.Contains(no, "An owner can accept it") {
		t.Errorf("a rule without exceptions: %q", no)
	}

	// Without internet: the one that asks for nothing can be created, and the one that asks for an address cannot.
	set(db.SandboxPolicy{EgressMode: "deny"})
	closed := db.SandboxAsk{ProjectID: shop, Template: "python", EgressMode: "restricted"}
	if no := check(closed); no != "" {
		t.Errorf("without internet: %q", no)
	}
	closed.EgressAllow = []string{"pypi.org:443"}
	if no := check(closed); !strings.Contains(no, "deny at most") {
		t.Errorf("an address, without internet: %q", no)
	}

	set(db.SandboxPolicy{})
	set(db.SandboxPolicy{ProjectID: lab})
	if left, _ := db.ListSandboxPolicies(ctx, pools.app, org); len(left) != 0 {
		t.Errorf("rules that permit everything: %+v", left)
	}
	if no := check(loose); no != "" {
		t.Errorf("without rules again: %q", no)
	}
	for _, bad := range []db.SandboxPolicy{{Isolation: "allow-container"}, {EgressMode: "all"}, {EgressAllow: []string{"@perl"}, EgressMode: "restricted"}, {EgressAllow: []string{"a.com"}}} {
		if _, err := db.SetSandboxPolicy(ctx, pools.app, org, bad, false, boss); !errors.Is(err, db.ErrInvalidSandbox) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}
