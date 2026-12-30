package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestPushWebhook(t *testing.T) {
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Migrate(ownerURL))
	appPool, err := db.Open(ctx, appURL)
	must(err)
	defer appPool.Close()
	systemPool, err := db.OpenSystem(ctx, ownerURL)
	must(err)
	defer systemPool.Close()

	stamp := time.Now().Format("150405.000000")
	newOrg := func(name string) string {
		t.Helper()
		var id string
		must(systemPool.QueryRow(ctx, `INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id::text`, name, name+stamp).Scan(&id))
		return id
	}
	login := func(org, role string) string {
		t.Helper()
		token, hash, err := auth.NewSessionToken()
		must(err)
		var user string
		must(systemPool.QueryRow(ctx, `
			INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
			VALUES ($1::uuid, $2, $2, $3, $3, 'x') RETURNING id::text`, org, role+org[:8]+stamp+"@example.com", role).Scan(&user))
		must(db.CreateSession(ctx, systemPool, org, user, hash, time.Now().Add(time.Hour)))
		return token
	}
	org := newOrg("hooks")
	owner, member, stranger := login(org, "owner"), login(org, "member"), login(newOrg("hooks-other"), "owner")
	project, err := db.CreateProject(ctx, appPool, org, "hooks", db.AuditActor{})
	must(err)
	app, err := db.CreateWorkload(ctx, appPool, org, db.Workload{
		ProjectID: project.ID, Name: "web", ImageOrSource: "pending-build", Runtime: "container", SourceKind: "git",
		GitURL: "https://github.com/example/web.git", GitRef: "main", MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1,
	}, db.AuditActor{})
	must(err)

	// A build needs a node that runs containers.
	_, err = systemPool.Exec(ctx, `
		INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb)
		VALUES ($1::uuid, 'worker', decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, 8192, 8192)`, org)
	must(err)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /hooks/github/{token}", GitHubWebhook(appPool, systemPool))
	tokens := WebhookTokensHandler(appPool, systemPool)
	mux.HandleFunc("GET /api/webhooks/workloads/{workloadID}", tokens)
	mux.HandleFunc("POST /api/webhooks/workloads/{workloadID}", tokens)
	mux.HandleFunc("DELETE /api/webhooks/workloads/{workloadID}/{webhookID}", tokens)
	do := func(request *http.Request) (int, string) {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response.Code, response.Body.String()
	}
	path := "/api/webhooks/workloads/" + app.ID
	call := func(session, method, path string) (int, string) {
		request := httptest.NewRequest(method, path, nil)
		request.Header.Set("Authorization", "Bearer "+session)
		return do(request)
	}
	push := func(token, secret, branch string) (int, string) {
		body := `{"ref":"refs/heads/` + branch + `"}`
		request := httptest.NewRequest("POST", "/hooks/github/"+token, strings.NewReader(body))
		request.Header.Set("X-GitHub-Event", "push")
		request.Header.Set("X-Hub-Signature-256", signGitHubBody(secret, []byte(body)))
		return do(request)
	}
	list := func() (items []db.WebhookToken) {
		t.Helper()
		code, body := call(owner, "GET", path)
		var answer struct{ Webhooks []db.WebhookToken }
		if must(json.Unmarshal([]byte(body), &answer)); code != 200 {
			t.Fatalf("list: %d %s", code, body)
		}
		return answer.Webhooks
	}

	if code, _ := call(member, "POST", path); code != 403 {
		t.Errorf("member creates: %d", code)
	}
	if code, _ := call(stranger, "GET", path); code != 404 {
		t.Errorf("other organization lists: %d", code)
	}
	code, body := call(owner, "POST", path)
	var created struct{ Token, Secret string }
	must(json.Unmarshal([]byte(body), &created))
	if code != 200 || created.Secret == "" || created.Secret == created.Token {
		t.Fatalf("create: %d %s", code, body)
	}

	// Seeing the address is not enough to start a build.
	if code, _ := push(created.Token, created.Token, "main"); code != 401 {
		t.Errorf("signed with the address: %d", code)
	}
	if code, body := push(created.Token, created.Secret, "work-in-progress"); code != 202 {
		t.Errorf("other branch: %d %s", code, body)
	}
	if code, body := push(created.Token, created.Secret, "main"); code != 200 || !strings.Contains(body, "build_id") {
		t.Errorf("push: %d %s", code, body)
	}
	items := list()
	if len(items) != 1 || items[0].Legacy || items[0].LastUsedAt == nil {
		t.Fatalf("list: %+v", items)
	}

	if code, _ := call(stranger, "DELETE", path+"/"+items[0].ID); code != 404 {
		t.Errorf("other organization revokes: %d", code)
	}
	if code, body := call(owner, "DELETE", path+"/"+items[0].ID); code != 200 {
		t.Errorf("revoke: %d %s", code, body)
	}
	if code, _ := call(owner, "DELETE", path+"/"+items[0].ID); code != 404 {
		t.Errorf("revoke twice: %d", code)
	}
	if code, _ := push(created.Token, created.Secret, "main"); code != 401 {
		t.Errorf("revoked: %d", code)
	}

	// Webhooks from before rc.1 start nothing, and the panel can point at them (#678).
	sum := sha256.Sum256([]byte("old" + stamp))
	_, err = systemPool.Exec(ctx, `INSERT INTO webhook_tokens (organization_id, workload_id, token_hash) VALUES ($1::uuid, $2::uuid, $3)`,
		org, app.ID, hex.EncodeToString(sum[:]))
	must(err)
	builds := func() (n int) {
		must(systemPool.QueryRow(ctx, `SELECT COUNT(*) FROM builds WHERE workload_id = $1::uuid`, app.ID).Scan(&n))
		return n
	}
	before := builds()
	if code, body := push("old"+stamp, "old"+stamp, "main"); code != 410 || !strings.Contains(body, "create a new one") {
		t.Errorf("legacy push: %d %s", code, body)
	}
	if after := builds(); after != before {
		t.Errorf("a legacy push started %d builds", after-before)
	}
	if items := list(); len(items) != 1 || !items[0].Legacy {
		t.Errorf("legacy: %+v", items)
	}
}
