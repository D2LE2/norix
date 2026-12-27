package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Pull requests with the same number in different repositories do not touch each other (#377).
func TestPreviewsOfTwoRepositories(t *testing.T) {
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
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
	var org string
	stamp := time.Now().Format("150405.000000")
	must(systemPool.QueryRow(ctx, `INSERT INTO organizations (name, slug) VALUES ('previews', $1) RETURNING id::text`, "previews"+stamp).Scan(&org))
	project, err := db.CreateProject(ctx, appPool, org, "previews", db.AuditActor{})
	must(err)
	_, err = systemPool.Exec(ctx, `
		INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb, cpu_cores)
		VALUES ($1::uuid, 'node-1', decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, 8192, 8192, 4)`, org)
	must(err)
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	t.Setenv("NORIX_GITHUB_WEBHOOK_SECRET", "s")
	t.Setenv("NORIX_GITHUB_TOKEN", "")
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "git.test")
	t.Setenv("NORIX_PREVIEW_ORG_ID", org)
	t.Setenv("NORIX_PREVIEW_PROJECT_ID", project.ID)

	handler := GitHubPreviewWebhook(appPool)
	send := func(action, repo string, want int) string {
		t.Helper()
		body := fmt.Sprintf(`{"action":%q,"number":5,"repository":{"full_name":%q,"clone_url":"https://git.test/%s.git"},"pull_request":{"head":{"sha":"abc","repo":{"full_name":%q}}}}`, action, repo, repo, repo)
		request := httptest.NewRequest(http.MethodPost, "/api/webhooks/github", strings.NewReader(body))
		request.Header.Set("X-Hub-Signature-256", signPreviewBody("s", []byte(body)))
		request.Header.Set("X-GitHub-Event", "pull_request")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != want {
			t.Fatalf("%s %s = %d %s", action, repo, response.Code, response.Body)
		}
		return response.Body.String()
	}
	// live lists the applications as "repository name", without the deleted ones.
	live := func() string {
		t.Helper()
		var names string
		must(systemPool.QueryRow(ctx, `
			SELECT COALESCE(string_agg(git_url || ' ' || name, ', ' ORDER BY git_url), '') FROM workloads
			WHERE project_id = $1::uuid AND status <> 'deleting'`, project.ID).Scan(&names))
		return names
	}
	a, b := db.PreviewWorkloadName("acme/web", 5), db.PreviewWorkloadName("other/web", 5)

	send("opened", "acme/web", http.StatusAccepted)
	send("opened", "other/web", http.StatusAccepted)
	send("synchronize", "acme/web", http.StatusAccepted)
	if got, want := live(), "https://git.test/acme/web.git "+a+", https://git.test/other/web.git "+b; got != want {
		t.Fatalf("applications = %s\nwant %s", got, want)
	}
	send("closed", "acme/web", http.StatusAccepted)
	if got, want := live(), "https://git.test/other/web.git "+b; got != want {
		t.Fatalf("after closing the first: %s\nwant %s", got, want)
	}

	// A preview of an older version is named only with the number. Its repository says whose it is.
	_, err = systemPool.Exec(ctx, `UPDATE workloads SET name = 'pr-5' WHERE project_id = $1::uuid AND name = $2`, project.ID, b)
	must(err)
	send("closed", "acme/web", http.StatusAccepted)
	send("synchronize", "other/web", http.StatusAccepted)
	if got, want := live(), "https://git.test/other/web.git pr-5"; got != want {
		t.Fatalf("old preview: %s\nwant %s", got, want)
	}
	send("closed", "other/web", http.StatusAccepted)
	if got := live(); got != "" {
		t.Fatalf("the old preview was not closed: %s", got)
	}

	t.Setenv("NORIX_PREVIEW_PROJECT_ID", "not-a-uuid")
	if body := send("opened", "acme/web", http.StatusInternalServerError); strings.Contains(body, "uuid") || strings.Contains(body, "SQLSTATE") {
		t.Fatalf("the answer has internal details: %s", body)
	}
}
