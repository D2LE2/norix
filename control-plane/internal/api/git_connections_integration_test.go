package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitprovider"
	"github.com/D2LE2/norix/control-plane/internal/gitprovider/simulated"
)

type gitFixture struct {
	*apiFixture
	mux                      *http.ServeMux
	provider                 *simulated.Provider
	owner, member, stranger  string
	projectID, nodeID, token string
	// Everything that the API answered: a secret must never be in it.
	answers strings.Builder
}

func newGitFixture(t *testing.T) *gitFixture {
	f := &gitFixture{apiFixture: newAPIFixture(t), mux: http.NewServeMux(), provider: simulated.New(t)}
	t.Setenv("NORIX_GITHUB_URL", f.provider.URL+"/github-web")
	t.Setenv("NORIX_GITHUB_API", f.provider.URL+"/github")
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1,git.test")
	t.Setenv("NORIX_PUBLIC_URL", "https://panel.test")
	t.Setenv("NORIX_PREVIEW_DOMAIN", "preview.test")
	GitConnections{AppPool: f.app, SystemPool: f.system}.Register(f.mux)
	_, f.owner = f.login(f.org, "owner")
	_, f.member = f.login(f.org, "member")
	_, f.stranger = f.login(f.newOrg("git-other"), "owner")
	f.projectID, _ = f.project("git")
	f.must(f.system.QueryRow(f.ctx, `
		INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb, cpu_cores)
		VALUES ($1::uuid, 'node-1', decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, 81920, 81920, 40) RETURNING id::text`, f.org).Scan(&f.nodeID))
	return f
}

// do sends a request and checks its status.
func (f *gitFixture) do(token, method, path, body string, want int) map[string]any {
	f.t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	f.mux.ServeHTTP(response, request)
	text := response.Body.String()
	if response.Code != want {
		f.t.Fatalf("%s %s = %d %s, want %d", method, path, response.Code, text, want)
	}
	f.answers.WriteString(text)
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	if out == nil {
		out = map[string]any{"error": strings.TrimSpace(text)}
	}
	return out
}

func (f *gitFixture) newApp(name string) db.Workload {
	f.t.Helper()
	app, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
		ProjectID: f.projectID, Name: name, Runtime: "container", SourceKind: "git", GitURL: "https://git.test/x/y.git", GitRef: "main", DockerfilePath: "Dockerfile",
		ImageOrSource: "pending-build", ContainerPort: 80, ReplicaCount: 1, CPUShares: 1024, MemoryLimitMB: 128,
	}, db.AuditActor{})
	f.must(err)
	return app
}

func (f *gitFixture) count(sql string, args ...any) (n int) {
	f.t.Helper()
	f.must(f.system.QueryRow(f.ctx, sql, args...).Scan(&n))
	return n
}

// send is a webhook of the provider.
func (f *gitFixture) send(connection, body string, headers map[string]string, want int) string {
	f.t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/hooks/git/"+connection, strings.NewReader(body))
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	f.mux.ServeHTTP(response, request)
	text, _ := io.ReadAll(response.Body)
	if response.Code != want {
		f.t.Fatalf("webhook %v = %d %s, want %d", headers, response.Code, text, want)
	}
	return string(text)
}

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestGitHubConnection(t *testing.T) {
	f := newGitFixture(t)
	f.do(f.member, "POST", "/api/git/github/start", `{}`, 403)
	start := f.do(f.owner, "POST", "/api/git/github/start", `{"organization":"acme"}`, 200)
	address, err := url.Parse(start["url"].(string))
	f.must(err)
	if address.Path != "/github-web/organizations/acme/settings/apps/new" {
		t.Fatalf("url = %s", address)
	}
	hook := start["manifest"].(map[string]any)["hook_attributes"].(map[string]any)["url"].(string)
	state := address.Query().Get("state")

	// Only the person who started can finish, and once.
	finish := func(token, state, code string, want int) map[string]any {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"state": state, "code": code})
		return f.do(token, "POST", "/api/git/github/finish", string(body), want)
	}
	_, admin := f.login(f.org, "admin")
	finish(f.owner, "invented", "good", 400)
	finish(admin, state, "good", 400)
	finish(f.stranger, state, "good", 400)
	connection := finish(f.owner, state, "good", 200)
	finish(f.owner, state, "good", 400)
	id := connection["id"].(string)
	if connection["ready"] != false || connection["account"] != "acme" || hook != "https://panel.test/hooks/git/"+id {
		t.Fatalf("connection = %v, hook %s", connection, hook)
	}
	again := f.do(f.owner, "POST", "/api/git/github/start", `{}`, 200)
	address, _ = url.Parse(again["url"].(string))
	if got := finish(f.owner, address.Query().Get("state"), "good", 400); !strings.Contains(got["error"].(string), "already connected") {
		t.Fatalf("the same account again: %v", got)
	}

	first := func(token string) map[string]any {
		t.Helper()
		return f.do(token, "GET", "/api/git/connections", "", 200)["connections"].([]any)[0].(map[string]any)
	}
	if first(f.owner)["ready"] != false {
		t.Fatal("it is ready before the person chooses the repositories")
	}
	f.provider.Install()
	if first(f.member)["ready"] != true {
		t.Fatal("it is not ready after the person chose the repositories")
	}
	f.do(f.member, "GET", "/api/git/connections/"+id+"/repositories", "", 403)
	f.do(f.stranger, "GET", "/api/git/connections/"+id+"/repositories", "", 404)
	list := f.do(f.owner, "GET", "/api/git/connections/"+id+"/repositories", "", 200)
	if list["total"] != 2.0 || len(list["repositories"].([]any)) != 2 {
		t.Fatalf("repositories = %v", list)
	}
	if got := f.do(f.owner, "GET", "/api/git/connections/"+id+"/branches?repository=1", "", 200); fmt.Sprint(got["branches"]) != "[main dev]" {
		t.Fatalf("branches = %v", got)
	}

	app, other := f.newApp("web"), f.newApp("web-dev")
	link := func(token, app string, repository int, push, pull bool, want int) map[string]any {
		t.Helper()
		return f.do(token, "PUT", "/api/apps/"+app+"/git", fmt.Sprintf(`{"connection_id":%q,"repository_id":%d,"on_push":%v,"on_pull_request":%v}`, id, repository, push, pull), want)
	}
	link(f.member, app.ID, 1, true, true, 403)
	link(f.stranger, app.ID, 1, true, true, 404)
	link(f.owner, app.ID, 99, true, true, 400)
	link(f.owner, app.ID, 1, true, true, 200)
	if got := link(f.owner, other.ID, 1, true, true, 400); !strings.Contains(got["error"].(string), "previews of this repository") {
		t.Fatalf("two apps with previews: %v", got)
	}
	link(f.owner, other.ID, 1, false, false, 200)
	if got, _ := db.GetWorkload(f.ctx, f.app, f.org, app.ID); got.GitURL != "https://git.test/acme/web.git" {
		t.Fatalf("the address of the app is %q", got.GitURL)
	}
	if simulated.Called(f.provider.Calls(), "POST /github/repos/acme/web/") != "" {
		t.Fatal("the App of GitHub does not need a webhook or a key in the repository")
	}

	builds := func(app string) int {
		return f.count(`SELECT count(*) FROM builds WHERE workload_id = $1::uuid`, app)
	}
	push := `{"ref":"refs/heads/%s","after":"abc","repository":{"id":%d}}`
	send := func(event, body, secret string, want int) string {
		t.Helper()
		return f.send(id, body, map[string]string{"X-GitHub-Event": event, "X-Hub-Signature-256": "sha256=" + sign(secret, body)}, want)
	}
	good := fmt.Sprintf(push, "main", 1)
	send("push", good, "wrong", 401)
	f.send(id, good, map[string]string{"X-GitHub-Event": "push"}, 401)
	f.send("00000000-0000-0000-0000-000000000000", good, map[string]string{"X-GitHub-Event": "push"}, 401)
	send("push", fmt.Sprintf(push, "dev", 1), simulated.WebhookSecret, 202)
	send("push", fmt.Sprintf(push, "main", 2), simulated.WebhookSecret, 202)
	if n := builds(app.ID) + builds(other.ID); n != 0 {
		t.Fatalf("%d builds before the good push", n)
	}
	send("push", good, simulated.WebhookSecret, 202)
	if builds(app.ID) != 1 || builds(other.ID) != 0 {
		t.Fatalf("builds = %d and %d", builds(app.ID), builds(other.ID))
	}

	// The node of the build asks for a token, only for that repository and only while it makes it.
	desired, err := db.ListDesiredBuildsForNode(f.ctx, f.app, f.org, f.nodeID)
	f.must(err)
	if len(desired) != 1 || !desired[0].AsksGitToken || desired[0].SSHPrivateKey != "" {
		t.Fatalf("desired = %+v", desired)
	}
	github, repository, err := db.GitHubOfBuild(f.ctx, f.app, f.org, f.nodeID, desired[0].ID)
	f.must(err)
	f.provider.Calls()
	token, err := github.CloneToken(f.ctx, repository)
	f.must(err)
	asked := simulated.Called(f.provider.Calls(), "POST /github/app/installations/70/access_tokens")
	if token != simulated.InstallationToken || !strings.Contains(asked, `"permissions":{"contents":"read"}`) || !strings.Contains(asked, `"repository_ids":[1]`) {
		t.Fatalf("token %q asked with %s", token, asked)
	}
	for _, wrong := range [][2]string{{app.ID, desired[0].ID}, {f.nodeID, app.ID}} {
		if _, _, err := db.GitHubOfBuild(f.ctx, f.app, f.org, wrong[0], wrong[1]); err == nil {
			t.Fatalf("a token for the node %s and the build %s", wrong[0], wrong[1])
		}
	}
	f.must(db.ApplyObservedBuild(f.ctx, f.app, f.org, db.ObservedBuild{ID: desired[0].ID, Status: "failed", Message: "x"}, db.AuditActor{}))
	if _, _, err := db.GitHubOfBuild(f.ctx, f.app, f.org, f.nodeID, desired[0].ID); err == nil {
		t.Fatal("a token for a build that ended")
	}

	// A pull request has a preview in its own network. One from a fork never has one.
	pull := func(action string, number, head int) string {
		return fmt.Sprintf(`{"action":%q,"number":%d,"repository":{"id":1},"pull_request":{"html_url":"https://github.test/acme/web/pull/%d","head":{"sha":"0123456789abcdef0123456789abcdef01234567","repo":{"id":%d}}}}`, action, number, number, head)
	}
	previews := func() int {
		return f.count(`SELECT count(*) FROM workloads w JOIN environments e ON e.id = w.environment_id
			WHERE w.project_id = $1::uuid AND e.slug = 'previews' AND e.isolated AND w.status <> 'deleting' AND w.git_ref = '0123456789abcdef0123456789abcdef01234567'`, f.projectID)
	}
	f.provider.Calls()
	send("pull_request", pull("opened", 6, 999), simulated.WebhookSecret, 202)
	if previews() != 0 || f.count(`SELECT count(*) FROM pr_previews WHERE organization_id = $1::uuid`, f.org) != 0 {
		t.Fatal("a fork has a preview")
	}
	// Something that is not a commit could be the branch of a fork.
	send("pull_request", strings.Replace(pull("opened", 7, 1), "0123456789abcdef0123456789abcdef01234567", "refs/pull/6/head", 1), simulated.WebhookSecret, 202)
	if previews() != 0 || f.count(`SELECT count(*) FROM pr_previews WHERE organization_id = $1::uuid`, f.org) != 0 {
		t.Fatal("a branch instead of a commit has a preview")
	}
	send("pull_request", pull("opened", 5, 1), simulated.WebhookSecret, 202)
	calls := f.provider.Calls()
	if previews() != 1 || !strings.Contains(simulated.Called(calls, "POST /github/repos/acme/web/issues/5/comments"), "https://pr-5.") {
		t.Fatalf("previews %d, calls %v", previews(), calls)
	}
	if !strings.Contains(strings.Join(calls, "\n"), `{"permissions":{"pull_requests":"write"},"repository_ids":[1]}`) {
		t.Fatalf("the comment needs only one permission: %v", calls)
	}
	if desired, err = db.ListDesiredBuildsForNode(f.ctx, f.app, f.org, f.nodeID); err != nil || len(desired) != 1 || !desired[0].AsksGitToken {
		t.Fatalf("the preview cannot read its repository: %+v, %v", desired, err)
	}
	stored, err := db.ListPRPreviews(f.ctx, f.app, f.org, f.projectID)
	f.must(err)
	if len(stored) != 1 || stored[0].PullURL != "https://github.test/acme/web/pull/5" || stored[0].AppID == "" {
		t.Fatalf("previews = %+v", stored)
	}
	send("pull_request", pull("synchronize", 5, 1), simulated.WebhookSecret, 202)
	send("pull_request", pull("closed", 5, 1), simulated.WebhookSecret, 202)
	calls = f.provider.Calls()
	if previews() != 0 || simulated.Called(calls, "PATCH /github/repos/acme/web/issues/comments/900") == "" {
		t.Fatalf("after closing it: %d, %v", previews(), calls)
	}

	// An app with another address does not listen to this repository any more.
	_, err = f.system.Exec(f.ctx, `UPDATE workloads SET git_url = 'https://git.test/else/where.git' WHERE id = $1::uuid`, app.ID)
	f.must(err)
	send("push", good, simulated.WebhookSecret, 202)
	if builds(app.ID) != 1 || f.do(f.owner, "GET", "/api/apps/"+app.ID+"/git", "", 200)["link"] != nil {
		t.Fatal("the link stays with another address")
	}
	link(f.owner, app.ID, 1, true, false, 200)

	f.do(f.member, "DELETE", "/api/git/connections/"+id, "", 403)
	f.do(f.stranger, "DELETE", "/api/git/connections/"+id, "", 404)
	if got := f.do(f.owner, "DELETE", "/api/git/connections/"+id, "", 200); got["clean"] != true {
		t.Fatalf("disconnect = %v", got)
	}
	if simulated.Called(f.provider.Calls(), "DELETE /github/app/installations/70") == "" {
		t.Fatal("the App stays installed")
	}
	send("push", good, simulated.WebhookSecret, 401)
	if got, err := db.GetWorkload(f.ctx, f.app, f.org, app.ID); err != nil || got.GitURL != "https://git.test/acme/web.git" {
		t.Fatalf("the app changed: %+v, %v", got, err)
	}
	f.noSecrets()
}

func TestGitLabAndGiteaConnections(t *testing.T) {
	for _, test := range []struct {
		provider, name, keys, hooks string
		headers                     func(event, secret, body string) map[string]string
		push, pull                  string
		pushEvent, pullEvent        string
		comment, change             string
	}{
		{
			provider: "gitlab", name: "acme/group/web", keys: "/api/v4/projects/1/deploy_keys", hooks: "/api/v4/projects/1/hooks",
			headers: func(event, secret, _ string) map[string]string {
				return map[string]string{"X-Gitlab-Event": event, "X-Gitlab-Token": secret}
			},
			push: `{"ref":"refs/heads/main","after":"abc","project":{"id":1}}`, pushEvent: "Push Hook",
			pull:      `{"project":{"id":1},"object_attributes":{"iid":5,"action":"%s","url":"https://lab.test/5","source_project_id":%d,"target_project_id":1,"last_commit":{"id":"0123456789abcdef0123456789abcdef01234567"}}}`,
			pullEvent: "Merge Request Hook", comment: "POST /api/v4/projects/1/merge_requests/5/notes", change: "PUT /api/v4/projects/1/merge_requests/5/notes/900",
		},
		{
			provider: "gitea", name: "acme/web", keys: "/api/v1/repos/acme/web/keys", hooks: "/api/v1/repos/acme/web/hooks",
			headers: func(event, secret, body string) map[string]string {
				return map[string]string{"X-Gitea-Event": event, "X-Gitea-Signature": sign(secret, body)}
			},
			push: `{"ref":"refs/heads/main","after":"abc","repository":{"id":1}}`, pushEvent: "push",
			pull:      `{"action":"%s","number":5,"repository":{"id":1},"pull_request":{"html_url":"https://tea.test/5","head":{"sha":"0123456789abcdef0123456789abcdef01234567","repo":{"id":%d}}}}`,
			pullEvent: "pull_request", comment: "POST /api/v1/repos/acme/web/issues/5/comments", change: "PATCH /api/v1/repos/acme/web/issues/comments/900",
		},
	} {
		t.Run(test.provider, func(t *testing.T) {
			f := newGitFixture(t)
			connect := func(token, address, key string, want int) map[string]any {
				t.Helper()
				body, _ := json.Marshal(map[string]string{"provider": test.provider, "address": address, "key": key})
				return f.do(token, "POST", "/api/git/connections", string(body), want)
			}
			connect(f.member, f.provider.URL, simulated.Key, 403)
			if got := connect(f.owner, f.provider.URL, "wrong", 400); !strings.Contains(got["error"].(string), "does not accept the key") {
				t.Fatalf("a wrong key: %v", got)
			}
			t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "git.test")
			connect(f.owner, f.provider.URL, simulated.Key, 400)
			connect(f.owner, "https://127.0.0.1", simulated.Key, 400)
			t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1,git.test")
			id := connect(f.owner, f.provider.URL, simulated.Key, 200)["id"].(string)
			if again := connect(f.owner, f.provider.URL, simulated.Key, 200)["id"].(string); again != id {
				t.Fatal("a new key for the same account made another connection")
			}
			if list := f.do(f.owner, "GET", "/api/git/connections/"+id+"/repositories", "", 200); list["total"] != 2.0 {
				t.Fatalf("repositories = %v", list)
			}
			if got := f.do(f.owner, "GET", "/api/git/connections/"+id+"/branches?repository=1", "", 200); fmt.Sprint(got["branches"]) != "[main dev]" {
				t.Fatalf("branches = %v", got)
			}

			app := f.newApp("web")
			f.provider.Calls()
			body := fmt.Sprintf(`{"connection_id":%q,"repository_id":1,"on_push":true,"on_pull_request":true}`, id)
			t.Setenv("NORIX_PUBLIC_URL", "")
			if got := f.do(f.owner, "PUT", "/api/apps/"+app.ID+"/git", body, 400); !strings.Contains(got["error"].(string), "NORIX_PUBLIC_URL") {
				t.Fatalf("without an address of the panel: %v", got)
			}
			t.Setenv("NORIX_PUBLIC_URL", "https://panel.test")
			for range 2 { // The second time there is nothing new to prepare.
				if got := f.do(f.owner, "PUT", "/api/apps/"+app.ID+"/git", body, 200)["link"].(map[string]any); got["repository"] != test.name || got["on_push"] != true {
					t.Fatalf("link = %v", got)
				}
			}
			calls := f.provider.Calls()
			key, hook := simulated.Called(calls, "POST "+test.keys), simulated.Called(calls, "POST "+test.hooks)
			if len(calls) != 2 || !strings.Contains(key, `"can_push":false`) || !strings.Contains(key, `"read_only":true`) || !strings.Contains(hook, "https://panel.test/hooks/git/"+id) {
				t.Fatalf("calls = %v", calls)
			}
			connection, err := db.GetGitConnection(f.ctx, f.app, f.org, id)
			f.must(err)
			secret := gitprovider.HookSecret(connection.WebhookSecret, 1)
			if !strings.Contains(hook, secret) || strings.Contains(hook, connection.WebhookSecret) {
				t.Fatal("the webhook of a repository must have its own secret")
			}

			f.send(id, test.push, test.headers(test.pushEvent, "wrong", test.push), 401)
			// Who administers another repository knows its secret, and not this one.
			f.send(id, test.push, test.headers(test.pushEvent, gitprovider.HookSecret(connection.WebhookSecret, 2), test.push), 401)
			f.send(id, test.push, test.headers(test.pushEvent, secret, test.push), 202)
			desired, err := db.ListDesiredBuildsForNode(f.ctx, f.app, f.org, f.nodeID)
			f.must(err)
			if len(desired) != 1 || desired[0].AsksGitToken || !strings.Contains(desired[0].SSHPrivateKey, "OPENSSH PRIVATE KEY") ||
				!strings.HasPrefix(desired[0].SSHKnownHost, "[127.0.0.1]:") || !strings.HasPrefix(desired[0].GitURL, "ssh://") {
				t.Fatalf("desired = %+v", desired)
			}

			pull := func(action string, head int) {
				t.Helper()
				body := fmt.Sprintf(test.pull, action, head)
				f.send(id, body, test.headers(test.pullEvent, secret, body), 202)
			}
			open, closed := "opened", "closed"
			if test.provider == "gitlab" {
				open, closed = "open", "close"
			}
			pull(open, 999)
			if n := f.count(`SELECT count(*) FROM pr_previews WHERE organization_id = $1::uuid`, f.org); n != 0 {
				t.Fatal("a fork has a preview")
			}
			pull(open, 1)
			desired, err = db.ListDesiredBuildsForNode(f.ctx, f.app, f.org, f.nodeID)
			f.must(err)
			if len(desired) != 1 || desired[0].GitRef != "0123456789abcdef0123456789abcdef01234567" || desired[0].SSHPrivateKey == "" {
				t.Fatalf("the preview = %+v", desired)
			}
			pull(closed, 1)
			calls = f.provider.Calls()
			if simulated.Called(calls, test.comment) == "" || simulated.Called(calls, test.change) == "" {
				t.Fatalf("comments = %v", calls)
			}

			if got := f.do(f.owner, "DELETE", "/api/git/connections/"+id, "", 200); got["clean"] != true {
				t.Fatalf("disconnect = %v", got)
			}
			calls = f.provider.Calls()
			if simulated.Called(calls, "DELETE "+test.keys+"/500") == "" || simulated.Called(calls, "DELETE "+test.hooks+"/300") == "" {
				t.Fatalf("something of Norix stays: %v", calls)
			}
			f.noSecrets()
		})
	}
}

// noSecrets looks at every answer, and at the tables.
func (f *gitFixture) noSecrets() {
	f.t.Helper()
	for _, secret := range []string{simulated.Key, simulated.WebhookSecret, simulated.InstallationToken, "PRIVATE KEY"} {
		if strings.Contains(f.answers.String(), secret) {
			f.t.Errorf("the API answered with %q", secret)
		}
		for _, table := range []string{"git_connections", "git_repositories", "git_connection_states", "audit_events"} {
			if n := f.count(`SELECT count(*) FROM `+table+` t WHERE t::text LIKE '%' || $1 || '%' OR t::text LIKE '%' || encode($1::bytea, 'hex') || '%'`, secret); n != 0 {
				f.t.Errorf("%s has %q in clear", table, secret)
			}
		}
	}
	if f.count(`SELECT count(*) FROM git_connection_states WHERE organization_id = $1::uuid AND expires_at < NOW()`, f.org) != 0 {
		f.t.Error("an old state stays")
	}
}
