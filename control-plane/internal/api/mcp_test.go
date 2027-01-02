package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The conversation of a client of each generation, and what an assistant can do (#603).
func TestAssistants(t *testing.T) {
	f := newAPIFixture(t)
	handler := NewAssistantHandler(f.app, f.system, f.api)
	connect := func(org, role string, scopes ...string) string {
		email, _ := f.login(org, role)
		var user string
		f.must(f.system.QueryRow(f.ctx, `SELECT id::text FROM users WHERE email = $1`, email).Scan(&user))
		_, token, err := db.CreateUserAPIToken(f.ctx, f.app, org, user, "claude", scopes, nil, db.AuditActor{})
		f.must(err)
		return token
	}
	send := func(token, body string, headers ...string) (int, string) {
		request := httptest.NewRequest(http.MethodPost, "http://panel.example.com/mcp", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		for i := 0; i < len(headers); i += 2 {
			request.Header.Set(headers[i], headers[i+1])
		}
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		return answer.Code, answer.Body.String()
	}
	use := func(token, tool, arguments string) string {
		t.Helper()
		_, body := send(token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+arguments+`}}`)
		var answer struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		if json.Unmarshal([]byte(body), &answer) != nil || len(answer.Result.Content) != 1 {
			t.Fatalf("%s: %s", tool, body)
		}
		if answer.Result.IsError {
			return "ERROR " + answer.Result.Content[0].Text
		}
		return answer.Result.Content[0].Text
	}
	has := func(got string, wanted ...string) {
		t.Helper()
		for _, part := range wanted {
			if !strings.Contains(got, part) {
				t.Errorf("%q is not in: %s", part, got)
			}
		}
	}

	admin := connect(f.org, "admin", db.ScopeAll, db.ScopeAssistant)
	looks := connect(f.org, "owner", db.ScopeRead, db.ScopeAssistant)
	personal := connect(f.newOrg("personal"), "owner", db.ScopeAll)
	_, session := f.login(f.newOrg("session"), "owner")

	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for what, token := range map[string]string{"nobody": "", "a personal token": personal, "a session": session} {
		if code, _ := send(token, list); code != http.StatusUnauthorized {
			t.Errorf("%s: %d", what, code)
		}
	}
	if code, _ := f.call(admin, "ProjectService/ListProjects", `{}`); code != http.StatusUnauthorized {
		t.Errorf("the token of an assistant works outside /mcp: %d", code)
	}
	if code, _ := send(admin, list, "Origin", "https://other.example.com"); code != http.StatusForbidden {
		t.Errorf("another site: %d", code)
	}
	if code, _ := send(admin, list, "Origin", "https://panel.example.com"); code != http.StatusOK {
		t.Errorf("the panel itself: %d", code)
	}

	// Before 2026-07-28.
	_, body := send(admin, `{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	has(body, `"protocolVersion":"2025-06-18"`, `"id":"a"`, `"tools"`)
	if code, body := send(admin, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted || body != "" {
		t.Errorf("notification: %d %s", code, body)
	}
	// Since 2026-07-28.
	const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}`
	const modern = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{` + meta + `}}`
	_, body = send(admin, modern, "MCP-Protocol-Version", mcpModern, "Mcp-Method", "tools/list")
	has(body, `"resultType":"complete"`, `"cacheScope":"private"`, "norix_scale")
	if code, body := send(admin, modern, "MCP-Protocol-Version", mcpModern); code != http.StatusBadRequest || !strings.Contains(body, "-32020") {
		t.Errorf("without its headers: %d %s", code, body)
	}
	if code, body := send(admin, strings.Replace(modern, mcpModern, "2030-01-01", 1), "MCP-Protocol-Version", "2030-01-01", "Mcp-Method", "tools/list"); code != http.StatusBadRequest || !strings.Contains(body, "-32022") {
		t.Errorf("a version that does not exist: %d %s", code, body)
	}

	project, _ := f.project("shop")
	_, body = send(looks, list)
	has(body, "norix_status")
	if strings.Contains(body, "norix_deploy") {
		t.Error("an assistant that can only look sees norix_deploy")
	}
	has(use(looks, "norix_create", `{"name":"web","image":"nginx:alpine"}`), "ERROR", "can only look")
	has(use(admin, "norix_create", `{"name":"web","image":"nginx:alpine"}`), "") // no server is online: it is created and waits
	f.must(func() error {
		_, err := f.system.Exec(f.ctx, `UPDATE workloads SET env_vars = '{"KEY":"top-secret"}', status = 'failed', last_error = 'no memory' WHERE project_id = $1::uuid`, project)
		return err
	}())
	status := use(looks, "norix_status", `{"app":"WEB"}`)
	has(status, `"status":"failed"`, "no memory", `"environment":"Production"`)
	if all := status + use(admin, "norix_list", `{}`); strings.Contains(all, "top-secret") {
		t.Error("a secret is in the answer")
	}
	has(use(admin, "norix_scale", `{"app":"web","replicas":2}`), "started")
	var replicas int
	f.must(f.system.QueryRow(f.ctx, `SELECT replica_count FROM workloads WHERE project_id = $1::uuid`, project).Scan(&replicas))
	if replicas != 2 {
		t.Errorf("replicas: %d", replicas)
	}
	has(use(looks, "norix_scale", `{"app":"web","replicas":3}`), "can only look")
	has(use(admin, "norix_idle", `{"app":"web","minutes":15}`), "ERROR", "more than one replica")
	has(use(admin, "norix_scale", `{"app":"web","replicas":1}`), "started")
	has(use(admin, "norix_idle", `{"app":"web","minutes":15}`), `"minutes":15`)

	// What it uses is in the answers, and what nobody measured is missing (#822).
	if got := use(looks, "norix_list", `{}`); strings.Contains(got, "memory_mb") || strings.Contains(got, "cpu_percent") {
		t.Errorf("without a measure: %s", got)
	}
	_, err := f.system.Exec(f.ctx, `
		WITH n AS (INSERT INTO nodes (organization_id, name, token_hash, status) VALUES ($1::uuid, 'n1', decode(md5(random()::text), 'hex'), 'online') RETURNING id)
		INSERT INTO usage_samples (organization_id, node_id, workload_id, replica_index, cpu_percent, memory_bytes, memory_limit_bytes)
		SELECT $1::uuid, n.id, w.id, i, 7.5, i * 50 * 1048576, 134217728 FROM n, workloads w, generate_series(1, 2) i WHERE w.project_id = $2::uuid`, f.org, project)
	f.must(err)
	has(use(looks, "norix_status", `{"app":"web"}`), `"cpu_percent":7.5`, `"memory_mb":100`, `"memory_limit_mb":128`)

	// The page names only an app that an assistant can find by its name.
	examples := func(token string) (int, string) {
		request := httptest.NewRequest(http.MethodGet, "/api/assistants/examples", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		answer := httptest.NewRecorder()
		AssistantExamplesHandler(f.app, f.system)(answer, request)
		return answer.Code, answer.Body.String()
	}
	_, person := f.login(f.org, "member")
	_, page := examples(person)
	has(page, `{"name":"web","status":"failed","replicas":1,"scale":false,"sleep":false,"previous":false}`)
	if code, _ := examples(""); code != http.StatusUnauthorized {
		t.Errorf("the examples without a session: %d", code)
	}
	_, page = examples(session)
	has(page, `{"apps":[]}`)

	// Two with the same name: it does nothing.
	other, _ := f.project("blog")
	_, err = db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: other, Name: "web", Runtime: "container", ImageOrSource: "nginx:alpine"}, db.AuditActor{})
	f.must(err)
	has(use(admin, "norix_scale", `{"app":"web","replicas":5}`), "ERROR", "several places", "blog", "shop")
	var changed int
	f.must(f.system.QueryRow(f.ctx, `SELECT count(*) FROM workloads WHERE organization_id = $1::uuid AND replica_count = 5`, f.org).Scan(&changed))
	if changed != 0 {
		t.Error("it acted on one of the two")
	}
	has(use(admin, "norix_status", `{"app":"web","project":"blog"}`), `"project":"blog"`)
	_, page = examples(person)
	has(page, `{"apps":[]}`)

	// Another organization sees nothing of this one.
	stranger := connect(f.newOrg("other"), "owner", db.ScopeAll, db.ScopeAssistant)
	has(use(stranger, "norix_status", `{"app":"web"}`), "nothing called")

	var records int
	f.must(f.system.QueryRow(f.ctx, `SELECT count(*) FROM audit_events WHERE organization_id = $1::uuid AND action = 'assistant.scale' AND metadata->>'assistant' = 'claude'`, f.org).Scan(&records))
	if records != 3 {
		t.Errorf("audit records: %d", records)
	}
}
