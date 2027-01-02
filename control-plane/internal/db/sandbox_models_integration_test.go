package db_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestNormalizeModelAddress(t *testing.T) {
	for _, c := range []struct{ provider, address, want string }{
		{"anthropic", "", "https://api.anthropic.com/v1"},
		{"openai", "https://api.openai.com/v1/", "https://api.openai.com/v1"},
		{"compatible", "https://openrouter.ai/api/v1/", "https://openrouter.ai/api/v1"},
		{"compatible", "models.example.com", "https://models.example.com/v1"},
		{"compatible", "http://192.168.1.20:11434", "http://192.168.1.20:11434/v1"},
		// What could send the key to another place, or reach what nobody can.
		{"openai", "https://evil.test/v1", ""},
		{"compatible", "", ""},
		{"compatible", "http://models.example.com/v1", ""},
		{"compatible", "http://203.0.113.9:80/v1", ""},
		{"compatible", "http://192.168.1.20/v1", ""},
		{"compatible", "http://169.254.169.254:80/v1", ""},
		{"compatible", "http://127.0.0.1:8080/v1", ""},
		{"compatible", "http://localhost:8080/v1", ""},
		{"compatible", "https://a:b@models.example.com/v1", ""},
		{"compatible", "https://models.example.com/v1?x=1", ""},
		{"compatible", "https://[::1]:80/v1", ""},
		{"compatible", "ftp://models.example.com", ""},
		{"other", "https://models.example.com", ""},
	} {
		got, err := db.NormalizeModelAddress(c.provider, c.address)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s %q: %q %v", c.provider, c.address, got, err)
		}
	}
}

func TestSandboxModels(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Models", "models-"+stamp+"@example.com")
	other, _ := seedTenant(t, ctx, pools.admin, "Other", "other-models-"+stamp+"@example.com")
	insert := func(sql string, args ...any) (id string) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	project := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'lab') RETURNING id::text`, org)
	second := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	theirs := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'theirs') RETURNING id::text`, other)
	node := insert(`INSERT INTO nodes (organization_id, name, token_hash) VALUES ($1::uuid, 'one', decode(md5(random()::text), 'hex')) RETURNING id::text`, org)
	wrongNode := insert(`INSERT INTO nodes (organization_id, name, token_hash) VALUES ($1::uuid, 'two', decode(md5(random()::text), 'hex')) RETURNING id::text`, org)
	actor := db.AuditActor{Email: "ana@example.com"}
	const secret = "sk-the-real-key"

	m, err := db.ConnectSandboxModel(ctx, pools.app, org, db.SandboxModel{Provider: "anthropic"}, secret, 1000, false, actor)
	must(err)
	if m.Name != "Anthropic" || m.State != "checking" || len(m.Budgets) != 1 || m.Budgets[0].Limit != 1000 || m.Budgets[0].Period != "day" {
		t.Fatalf("connected: %+v", m)
	}
	if _, err := db.ConnectSandboxModel(ctx, pools.app, org, db.SandboxModel{Provider: "anthropic"}, secret, 0, false, actor); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("twice the same name: %v", err)
	}
	sandbox := func(name, project string) string {
		return insert(`INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, tier, model_id)
			VALUES ($1::uuid, $2::uuid, $3, 'blank', 'running', 3600, 1, 64, 'restricted', NOW() + INTERVAL '1 hour', $4::uuid, 'gvisor', $5::uuid) RETURNING id::text`, org, project, name, node, m.ID)
	}
	lab, shop := sandbox("lab", project), sandbox("shop", second)
	ask := func(id string) db.ModelAsk {
		return db.ModelAsk{SandboxID: id, Method: "POST", Path: "/v1/messages", Model: "small", RequestBytes: 400, MaxOutput: 100}
	}
	start := func(asked db.ModelAsk) db.ModelAnswer {
		t.Helper()
		answer, err := db.StartModelCall(ctx, pools.app, org, node, asked)
		must(err)
		if (answer.Status == 200) != (answer.Value == secret) {
			t.Fatalf("the key goes only with a yes: %+v", answer)
		}
		return answer
	}
	end := func(e db.ModelEnd) {
		t.Helper()
		must(db.EndModelCall(ctx, pools.app, org, node, e))
	}
	spend := func(id string, input, cached, output int64) {
		t.Helper()
		answer := start(ask(id))
		if answer.Status != 200 {
			t.Fatalf("refused: %+v", answer)
		}
		end(db.ModelEnd{CallID: answer.CallID, Status: 200, Known: true, Input: input, Cached: cached, Output: output})
	}
	now := func() db.SandboxModel {
		t.Helper()
		all, err := db.ListSandboxModels(ctx, pools.app, org)
		must(err)
		return all[0]
	}

	// Another node, another organization, and a path that is not counted.
	if answer, err := db.StartModelCall(ctx, pools.app, org, wrongNode, ask(lab)); err != nil || answer.Status != 403 || answer.Value != "" {
		t.Errorf("a node asks for a sandbox of another one: %+v %v", answer, err)
	}
	if answer, err := db.StartModelCall(ctx, pools.app, other, node, ask(lab)); err != nil || answer.Status != 403 || answer.Value != "" {
		t.Errorf("another organization: %+v %v", answer, err)
	}
	for _, c := range []struct {
		method, path string
		status       int32
	}{
		{"POST", "/v1/messages/batches", 404}, {"GET", "/v1/files", 404}, {"POST", "/v1/messages/", 404}, {"DELETE", "/v1/models/x", 404},
		{"GET", "/v1/models/../files", 404}, {"GET", "/v1/models/%2e%2e/files", 404}, {"POST", "/v1/chat/completions", 404}, {"POST", "/messages", 404},
		{"GET", "/v1/models", 200}, {"GET", "/v1/models/small", 200}, {"POST", "/v1/messages/count_tokens", 200},
	} {
		if answer := start(db.ModelAsk{SandboxID: lab, Method: c.method, Path: c.path}); answer.Status != c.status || answer.CallID != "" {
			t.Errorf("%s %s: %+v", c.method, c.path, answer)
		}
	}

	// It counts what the provider says, and once.
	first := start(ask(lab))
	if first.URL != "https://api.anthropic.com/v1/messages" || first.Header != "x-api-key" {
		t.Errorf("where it goes: %+v", first)
	}
	done := db.ModelEnd{CallID: first.CallID, Status: 200, Known: true, Input: 100, Cached: 50, Output: 10}
	must(db.EndModelCall(ctx, pools.app, org, wrongNode, done))
	end(done)
	end(done)
	if got := now(); got.State != "works" || got.Month != (db.ModelTokens{Requests: 1, Input: 100, Cached: 50, Output: 10}) || got.Budgets[0].Used != 160 || got.Sandboxes != 2 {
		t.Errorf("after one: %+v", got)
	}
	// An error of the provider costs nothing. An answer that nobody could count is not a zero.
	end(db.ModelEnd{CallID: start(ask(lab)).CallID, Status: 529})
	if got := now().Month; got.Requests != 1 || got.UnknownRequests != 0 {
		t.Errorf("after an error: %+v", got)
	}
	end(db.ModelEnd{CallID: start(ask(lab)).CallID, Status: 0})
	end(db.ModelEnd{CallID: start(ask(lab)).CallID, Status: 200, Input: 30, Output: 4})
	if got := now(); got.Month.Requests != 1 || got.Month.UnknownRequests != 2 || got.Month.UnknownTokens != 234 || got.Budgets[0].Used != 394 {
		t.Errorf("not known: %+v", got)
	}

	// Many at once: each one keeps 200, so only the ones that fit go on, and the budget is not passed by more than one.
	var all sync.WaitGroup
	answers := make([]db.ModelAnswer, 20)
	for i := range answers {
		all.Go(func() { answers[i], _ = db.StartModelCall(ctx, pools.app, org, node, ask(lab)) })
	}
	all.Wait()
	yes := 0
	for _, answer := range answers {
		if answer.Status == 200 {
			yes++
			defer end(db.ModelEnd{CallID: answer.CallID, Status: 500})
		} else if answer.Status != 429 || answer.Retry == 0 || !strings.Contains(answer.Message, "wait") {
			t.Errorf("one of many: %+v", answer)
		}
	}
	if yes != 4 { // 394 + 4 * 200 passes 1000.
		t.Errorf("%d went on at once", yes)
	}
	for _, answer := range answers {
		if answer.Status == 200 {
			end(db.ModelEnd{CallID: answer.CallID, Status: 200, Known: true, Input: 100, Output: 60})
		}
	}
	// Used up: the next one is refused with its reason, for all the sandboxes, and more budget opens it.
	if answer := start(ask(shop)); answer.Status != 429 || answer.Retry != 0 || answer.Code != "insufficient_quota" || !strings.Contains(answer.Message, "1,000 tokens a day, for all the sandboxes of the team") {
		t.Errorf("used up: %+v", answer)
	}
	item, err := db.GetSandbox(ctx, pools.app, org, shop)
	must(err)
	if month, usedUp, err := db.SandboxModelMonth(ctx, pools.app, item); err != nil || month.Requests != 0 || usedUp == nil || usedUp.Unit != "tokens" {
		t.Errorf("what its page says: %+v %+v %v", month, usedUp, err)
	}
	budget := now().Budgets[0]
	set := func(b db.ModelBudget) error {
		t.Helper()
		_, err := db.SetSandboxModelBudget(ctx, pools.app, org, m.ID, b, actor)
		return err
	}
	must(set(db.ModelBudget{ID: budget.ID, Limit: 100_000}))
	spend(shop, 1, 0, 1)

	// Of each sandbox, and of a project.
	must(set(db.ModelBudget{Scope: "sandbox", Unit: "tokens", Period: "month", Limit: 500}))
	if answer := start(ask(lab)); answer.Status != 429 || !strings.Contains(answer.Message, "for each sandbox") {
		t.Errorf("one sandbox: %+v", answer)
	}
	spend(shop, 1, 0, 1)
	must(set(db.ModelBudget{Scope: "project", ProjectID: second, Unit: "tokens", Period: "week", Limit: 4}))
	if answer := start(ask(shop)); answer.Status != 429 || !strings.Contains(answer.Message, "for this project") {
		t.Errorf("one project: %+v", answer)
	}
	for name, b := range map[string]db.ModelBudget{
		"the same twice":         {Scope: "sandbox", Unit: "tokens", Period: "month", Limit: 5},
		"a project of others":    {Scope: "project", ProjectID: theirs, Unit: "tokens", Period: "day", Limit: 5},
		"no project":             {Scope: "project", Unit: "tokens", Period: "day", Limit: 5},
		"a project for the team": {Scope: "organization", ProjectID: second, Unit: "tokens", Period: "week", Limit: 5},
		"dollars without prices": {Scope: "organization", Unit: "usd", Period: "month", Limit: 5},
		"no limit":               {Scope: "organization", Unit: "tokens", Period: "month"},
		"an hour":                {Scope: "organization", Unit: "tokens", Period: "hour", Limit: 5},
		"of another model":       {ID: theirs, Limit: 5},
	} {
		if err := set(b); err == nil {
			t.Errorf("a budget with %s", name)
		}
	}
	for _, b := range now().Budgets {
		if b.Scope != "organization" {
			must(set(db.ModelBudget{ID: b.ID}))
		}
	}

	// In dollars, with the prices of a person. What has no price does not pass.
	_, err = db.SetSandboxModelPrices(ctx, pools.app, org, m.ID, []db.ModelPrice{{Model: "small", Input: 1, Cached: 0.1, Output: 10}}, actor)
	must(err)
	must(set(db.ModelBudget{Scope: "organization", Unit: "usd", Period: "month", Limit: 0.01}))
	without := ask(lab)
	without.Model = "large"
	if answer := start(without); answer.Status != 403 || answer.Code != "model_without_price" {
		t.Errorf("without a price: %+v", answer)
	}
	spend(lab, 1000, 10000, 1000)
	if got := now(); fmt.Sprintf("%.4f", got.Month.USD) != "0.0120" {
		t.Errorf("the cost: %+v", got.Month)
	}
	if answer := start(ask(lab)); answer.Status != 429 || !strings.Contains(answer.Message, "$0.01 a month") {
		t.Errorf("used up in dollars: %+v", answer)
	}
	for _, b := range now().Budgets {
		must(set(db.ModelBudget{ID: b.ID}))
	}

	// Requests in a minute.
	two := int32(2)
	_, again, err := db.ChangeSandboxModel(ctx, pools.app, org, m.ID, db.ModelChange{PerMinute: &two}, actor)
	must(err)
	if again {
		t.Error("the key did not change")
	}
	for i := range 3 {
		answer := start(ask(shop))
		if (answer.Status == 200) != (i < 2) || i == 2 && (answer.Status != 429 || answer.Retry < time.Second || answer.Retry > time.Minute) {
			t.Errorf("request %d of a minute: %+v", i, answer)
		}
		end(db.ModelEnd{CallID: answer.CallID, Status: 200, Known: true, Input: 1, Output: 1})
	}
	zero := int32(0)
	_, _, err = db.ChangeSandboxModel(ctx, pools.app, org, m.ID, db.ModelChange{PerMinute: &zero}, actor)
	must(err)

	// One that nobody ended counts as not known after an hour, and not before.
	before := now().Month
	lost := start(ask(shop))
	must(db.ForgetLostModelCalls(ctx, pools.app, org))
	if now().Month != before {
		t.Error("a request that is being answered was counted")
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_model_calls SET started_at = NOW() - INTERVAL '2 hours' WHERE id = $1::uuid`, lost.CallID)
	must(err)
	must(db.ForgetLostModelCalls(ctx, pools.app, org))
	if got := now().Month; got.UnknownRequests != before.UnknownRequests+1 || got.UnknownTokens != before.UnknownTokens+200 {
		t.Errorf("a request without an end: %+v", got)
	}

	// The refused key, and another one.
	end(db.ModelEnd{CallID: start(ask(shop)).CallID, Status: 401})
	if got := now(); got.State != "key_refused" {
		t.Errorf("the key was refused: %+v", got)
	}
	renewed := secret
	if got, again, err := db.ChangeSandboxModel(ctx, pools.app, org, m.ID, db.ModelChange{Key: &renewed}, actor); err != nil || !again || got.State != "checking" {
		t.Errorf("another key: %+v %v", got, err)
	}
	local, err := db.ConnectSandboxModel(ctx, pools.app, org, db.SandboxModel{Provider: "compatible", Address: "https://models.example.com/v1"}, secret, 0, true, actor)
	must(err)
	if local.Name != "models.example.com" || len(local.Budgets) != 0 {
		t.Errorf("another one: %+v", local)
	}
	evil := "https://evil.example.net/v1"
	if _, _, err := db.ChangeSandboxModel(ctx, pools.app, org, local.ID, db.ModelChange{Address: &evil}, actor); err == nil {
		t.Error("the key went to another address")
	}

	// Who used what, also of one that ended.
	_, err = pools.admin.Exec(ctx, `DELETE FROM sandboxes WHERE id = $1::uuid`, lab)
	must(err)
	usage := func(by string) []db.ModelUsage {
		t.Helper()
		all, err := db.ListSandboxModelUsage(ctx, pools.app, org, m.ID, time.Now(), time.Now(), by)
		must(err)
		return all
	}
	if all := usage("sandbox"); len(all) != 2 || all[0].SandboxName != "lab" || all[0].ProjectID != project || all[0].Tokens.Cached != 10050 {
		t.Errorf("by sandbox: %+v", all)
	}
	if all := usage("project"); len(all) != 2 {
		t.Errorf("by project: %+v", all)
	}
	if all := usage("day"); len(all) != 1 || all[0].Tokens != now().Month {
		t.Errorf("by day: %+v", all)
	}
	if all := usage("model"); len(all) != 1 || all[0].Model != "small" {
		t.Errorf("by model: %+v", all)
	}

	// Another organization sees nothing, and changes nothing.
	if all, err := db.ListSandboxModels(ctx, pools.app, other); err != nil || len(all) != 0 {
		t.Errorf("the models of another organization: %v %v", all, err)
	}
	if err := db.DisconnectSandboxModel(ctx, pools.app, other, m.ID, actor); err == nil {
		t.Error("another organization disconnected it")
	}
	var plain bool
	must(pools.admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandbox_models m WHERE convert_from(key_ciphertext, 'LATIN1') LIKE '%the-real%')
		OR EXISTS (SELECT 1 FROM audit_events a WHERE a.organization_id = $1::uuid AND a::text LIKE '%the-real%')`, org).Scan(&plain))
	if plain {
		t.Error("the key is in the database")
	}

	// Without the model, the sandbox goes on and knows why it does not answer.
	must(db.DisconnectSandboxModel(ctx, pools.app, org, m.ID, actor))
	if answer := start(ask(shop)); answer.Status != 403 || answer.Code != "model_disconnected" {
		t.Errorf("disconnected: %+v", answer)
	}
	if item, err := db.GetSandbox(ctx, pools.app, org, shop); err != nil || item.ModelID != m.ID || item.ModelName != "" {
		t.Errorf("its sandbox: %+v %v", item, err)
	}
}
