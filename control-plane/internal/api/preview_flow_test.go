package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// From the webhook of GitHub to an address that opens, and back (#350). The node and GitHub are simulated.
func TestPreviewFromOpenedToClosed(t *testing.T) {
	f := newAPIFixture(t)
	project, team := f.project("previews")
	var node string
	f.must(f.system.QueryRow(f.ctx, `
		INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb, cpu_cores)
		VALUES ($1::uuid, 'node-1', decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, 8192, 8192, 4) RETURNING id::text`, f.org).Scan(&node))
	var comments []string
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		comments = append(comments, r.Method+" "+r.URL.Path+" "+string(body))
		if r.Header.Get("Authorization") != "Bearer gh-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":77}`))
	}))
	defer github.Close()
	for name, value := range map[string]string{
		"NORIX_GITHUB_WEBHOOK_SECRET": "s", "NORIX_GITHUB_TOKEN": "gh-token", "NORIX_GITHUB_API": github.URL,
		"NORIX_GIT_SSRF_ALLOWLIST": "git.test", "NORIX_PREVIEW_DOMAIN": "preview.example.com",
		"NORIX_PREVIEW_ORG_ID": f.org, "NORIX_PREVIEW_PROJECT_ID": project,
	} {
		t.Setenv(name, value)
	}
	type answer struct {
		Skipped    string
		PreviewURL string `json:"preview_url"`
		WorkloadID string `json:"workload_id"`
		BuildID    string `json:"build_id"`
	}
	send := func(action, from string, number int, sha string, want int) (got answer) {
		t.Helper()
		body := fmt.Sprintf(`{"action":%q,"number":%d,"repository":{"full_name":"acme/web","clone_url":"https://git.test/acme/web.git"},
			"pull_request":{"head":{"sha":%q,"ref":"feature","repo":{"full_name":%q}}}}`, action, number, sha, from)
		request := httptest.NewRequest(http.MethodPost, "/api/webhooks/github", strings.NewReader(body))
		request.Header.Set("X-Hub-Signature-256", signPreviewBody("s", []byte(body)))
		request.Header.Set("X-GitHub-Event", "pull_request")
		response := httptest.NewRecorder()
		GitHubPreviewWebhook(f.app).ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("%s: %d %s", action, response.Code, response.Body)
		}
		_ = json.Unmarshal(response.Body.Bytes(), &got)
		return got
	}
	route := func(host string) string {
		t.Helper()
		plan, err := db.ForceDesiredEdgePlan(f.ctx, f.app, f.org, node)
		f.must(err)
		for _, item := range plan.Routes {
			if item.Hostname == host {
				return item.Action
			}
		}
		return ""
	}

	first := send("opened", "acme/web", 7, "1111111111111111111111111111111111111111", http.StatusAccepted)
	host := db.PreviewHostname("acme/web", 7)
	if first.PreviewURL != "https://"+host || !strings.HasSuffix(host, ".preview.example.com") {
		t.Fatalf("address: %q", first.PreviewURL)
	}
	again := send("synchronize", "acme/web", 7, "2222222222222222222222222222222222222222", http.StatusAccepted)
	if again.WorkloadID != first.WorkloadID || again.BuildID == first.BuildID {
		t.Fatalf("a push makes another app: %+v, before %+v", again, first)
	}
	builds, err := db.ListDesiredBuildsForNode(f.ctx, f.app, f.org, node)
	f.must(err)
	var commit string
	for _, build := range builds {
		if build.ID == again.BuildID {
			commit = build.GitRef
		}
	}
	if commit != "2222222222222222222222222222222222222222" {
		t.Fatalf("the node builds %q", commit)
	}

	// The node builds it and starts the container.
	f.must(db.ApplyObservedBuild(f.ctx, f.app, f.org, db.ObservedBuild{ID: again.BuildID, Status: "succeeded", Image: "norix/pr:7"}, db.AuditActor{}))
	desired, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, node)
	f.must(err)
	if len(desired) != 1 || desired[0].Image != "norix/pr:7" {
		t.Fatalf("the node runs %+v", desired)
	}
	f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, node, []db.ObservedWorkload{{
		ID: desired[0].ID, Status: "running", ContainerID: "c1", ObservedGeneration: desired[0].DesiredGeneration,
	}}))
	if got := route(host); got != "upsert" {
		t.Fatalf("the proxy does not open the address: %q", got)
	}
	if len(comments) != 2 || !strings.HasPrefix(comments[0], "POST /repos/acme/web/issues/7/comments") ||
		!strings.HasPrefix(comments[1], "PATCH /repos/acme/web/issues/comments/77") || !strings.Contains(comments[1], first.PreviewURL) {
		t.Fatalf("comments = %q", comments)
	}

	// Anyone can open a pull request from a copy of the repository: its code does not run here.
	if fork := send("opened", "someone/web", 8, "3333333333333333333333333333333333333333", http.StatusAccepted); fork.WorkloadID != "" || fork.Skipped == "" {
		t.Fatalf("a fork has a preview: %+v", fork)
	}
	_, err = db.SetTeamQuota(f.ctx, f.app, f.org, db.TeamQuota{TeamID: team, MaxPreviews: 1})
	f.must(err)
	send("opened", "acme/web", 9, "4444444444444444444444444444444444444444", http.StatusUnprocessableEntity)
	send("synchronize", "acme/web", 7, "5555555555555555555555555555555555555555", http.StatusAccepted)

	send("closed", "acme/web", 7, "5555555555555555555555555555555555555555", http.StatusAccepted)
	if got := route(host); got != "delete" {
		t.Fatalf("the proxy keeps the address: %q", got)
	}
	previews, err := db.ListPRPreviews(f.ctx, f.app, f.org, project)
	f.must(err)
	if len(previews) != 1 || previews[0].Status != "destroyed" || previews[0].AppID != "" {
		t.Fatalf("previews = %+v", previews)
	}
	send("closed", "acme/web", 7, "", http.StatusAccepted)
}
