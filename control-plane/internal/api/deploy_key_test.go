package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"golang.org/x/crypto/ssh"
)

func TestDeployKey(t *testing.T) {
	f := newAPIFixture(t)
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "git.test")
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	_, stranger := f.login(f.newOrg("second"), "owner")
	project, _ := f.project("private")
	var node string
	f.must(f.system.QueryRow(f.ctx, `
		INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb, cpu_cores)
		VALUES ($1::uuid, 'node-1', decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, 8192, 8192, 4) RETURNING id::text`, f.org).Scan(&node))
	const private, public = "git@git.test:acme/web.git", "https://git.test/acme/web.git"
	app, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{
		ProjectID: project, Name: "web", ImageOrSource: "pending-build", Runtime: "container", SourceKind: "git",
		GitURL: private, GitRef: "main", MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1,
	}, db.AuditActor{})
	f.must(err)
	var stack string
	f.must(f.system.QueryRow(f.ctx, `
		INSERT INTO compose_stacks (organization_id, project_id, environment_id, name, git_url, git_ref, compose_path, desired_action, assigned_node_id)
		SELECT $1::uuid, $2::uuid, id, 'todo', $3, 'main', 'compose.yml', 'up', $4::uuid FROM environments WHERE project_id = $2::uuid RETURNING id::text`, f.org, project, private, node).Scan(&stack))

	mux := http.NewServeMux()
	mux.HandleFunc("/api/apps/{id}/deploy-key", DeployKeyHandler(f.app, f.system, db.AppDeployKey))
	mux.HandleFunc("/api/compose/{id}/deploy-key", DeployKeyHandler(f.app, f.system, db.ComposeDeployKey))
	var answers strings.Builder
	call := func(token, method, path string) (int, string) {
		t.Helper()
		request := httptest.NewRequest(method, "/api/"+path+"/deploy-key", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		answers.WriteString(response.Body.String())
		var got struct {
			PublicKey string `json:"public_key"`
		}
		_ = json.Unmarshal(response.Body.Bytes(), &got)
		return response.Code, got.PublicKey
	}
	// sent is the private key that the node receives with a build, as its public part.
	open := func(key string) string {
		t.Helper()
		if key == "" {
			return ""
		}
		signer, err := ssh.ParsePrivateKey([]byte(key))
		f.must(err)
		return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	}
	sent := func(url string) string {
		t.Helper()
		_, err := db.CreateBuild(f.ctx, f.app, f.org, app.ID, url, "main", "Dockerfile", 80, nil, db.AuditActor{})
		f.must(err)
		builds, err := db.ListDesiredBuildsForNode(f.ctx, f.app, f.org, node)
		f.must(err)
		if len(builds) != 1 {
			t.Fatalf("builds = %d", len(builds))
		}
		return open(builds[0].SSHPrivateKey)
	}

	path := "apps/" + app.ID
	if code, _ := call(owner, "GET", path); code != 404 {
		t.Errorf("without a key: %d", code)
	}
	if got := sent(private); got != "" {
		t.Errorf("the node got %q without a key", got)
	}
	code, first := call(owner, "POST", path)
	if code != 200 || !strings.HasPrefix(first, "ssh-ed25519 ") || !strings.HasSuffix(first, " norix-"+app.ID) {
		t.Fatalf("create: %d %q", code, first)
	}
	if code, got := call(member, "GET", path); code != 200 || got != first {
		t.Errorf("a member sees the public part: %d %q", code, got)
	}
	if got := sent(private); got == "" || !strings.HasPrefix(first, got) {
		t.Errorf("the node got another key: %q", got)
	}
	if got := sent(public); got != "" {
		t.Error("the key travels with an address that does not use it")
	}
	if _, second := call(owner, "POST", path); second == first || !strings.HasPrefix(second, sent(private)) {
		t.Error("a new key does not replace the old one")
	}

	for name, test := range map[string]struct {
		token, method, path string
		want                int
	}{
		"a member creates":            {member, "POST", path, 403},
		"a member deletes":            {member, "DELETE", path, 403},
		"another organization looks":  {stranger, "GET", path, 404},
		"another organization makes":  {stranger, "POST", path, 404},
		"another organization erases": {stranger, "DELETE", path, 404},
		"nobody":                      {"", "GET", path, 401},
		"an app that is not":          {owner, "POST", "apps/nothing", 404},
	} {
		if code, _ := call(test.token, test.method, test.path); code != test.want {
			t.Errorf("%s: %d, want %d", name, code, test.want)
		}
	}

	_, ofStack := call(owner, "POST", "compose/"+stack)
	stacks, err := db.ListDesiredComposeStacksForNode(f.ctx, f.app, f.org, node)
	f.must(err)
	if len(stacks) != 1 || ofStack == "" || !strings.HasPrefix(ofStack, open(stacks[0].SSHPrivateKey)) {
		t.Errorf("the key of an app with Compose does not reach the node: %q", ofStack)
	}

	var stored string
	f.must(f.system.QueryRow(f.ctx, `
		SELECT string_agg(encode(private_key_enc, 'escape') || public_key, '') || (SELECT string_agg(metadata::text, '') FROM audit_events WHERE organization_id = $1::uuid)
		FROM deploy_keys WHERE organization_id = $1::uuid`, f.org).Scan(&stored))
	if strings.Contains(stored+answers.String(), "PRIVATE KEY") {
		t.Error("the private key is in an answer, in the audit log or without encryption")
	}
	if code, _ := call(owner, "DELETE", path); code != 200 {
		t.Errorf("delete: %d", code)
	}
	if got := sent(private); got != "" {
		t.Error("a deleted key still goes to the node")
	}
}
