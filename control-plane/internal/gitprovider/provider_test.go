package gitprovider

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAddress(t *testing.T) {
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "")
	for _, address := range []string{
		"", "ftp://git.example.com", "http://93.184.216.34", "https://user:pass@93.184.216.34", "https://93.184.216.34/?a=b",
		// The services inside the network of the panel, and the machine itself.
		"https://127.0.0.1", "https://[::1]", "https://10.0.0.5", "https://192.168.1.2:3000", "https://169.254.169.254", "https://[::ffff:127.0.0.1]", "https://100.64.1.1", "https://localhost",
	} {
		if got, err := Address(address); err == nil {
			t.Errorf("Address(%q) = %q", address, got)
		}
	}
	if got, err := Address(" https://93.184.216.34/git/ "); err != nil || got != "https://93.184.216.34/git" {
		t.Fatalf("a public one: %q, %v", got, err)
	}
	// The one who runs the panel allows a private one, also without TLS.
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "10.0.0.0/8")
	if got, err := Address("http://10.0.0.5:3000"); err != nil || got != "http://10.0.0.5:3000" {
		t.Fatalf("an allowed one: %q, %v", got, err)
	}
	if _, err := Address("https://192.168.1.2"); err == nil {
		t.Fatal("another private one was accepted")
	}
}

func TestTheKeyDoesNotFollowARedirect(t *testing.T) {
	stolen := ""
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { stolen = r.Header.Get("Authorization") }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) }))
	defer server.Close()
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	git, err := New(Gitea, server.URL, "secret-key")
	if err != nil {
		t.Fatal(err)
	}
	_, err = git.Account(t.Context())
	if err == nil || stolen != "" || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("the redirect got %q, and the error is %v", stolen, err)
	}
}

func TestVerify(t *testing.T) {
	body := []byte(`{"a":1}`)
	mac := hmac.New(sha256.New, []byte("s"))
	mac.Write(body)
	good := hex.EncodeToString(mac.Sum(nil))
	for _, test := range []struct {
		provider, name, value, secret string
		want                          bool
	}{
		{GitHub, "X-Hub-Signature-256", "sha256=" + good, "s", true},
		{GitHub, "X-Hub-Signature-256", good, "s", false},
		{GitHub, "X-Hub-Signature-256", "sha256=" + good, "other", false},
		{GitHub, "X-Hub-Signature-256", "sha256=" + good, "", false},
		{GitHub, "X-Gitlab-Token", "s", "s", false},
		{Gitea, "X-Gitea-Signature", good, "s", true},
		{Gitea, "X-Gitea-Signature", "", "s", false},
		{Gitea, "X-Gitea-Signature", "zz", "s", false},
		{GitLab, "X-Gitlab-Token", "s", "s", true},
		{GitLab, "X-Gitlab-Token", "S", "s", false},
		{GitLab, "X-Gitlab-Token", "", "", false},
	} {
		header := http.Header{}
		header.Set(test.name, test.value)
		if got := Verify(test.provider, test.secret, header, body); got != test.want {
			t.Errorf("%+v = %v", test, got)
		}
	}
}

func TestParse(t *testing.T) {
	pull := func(action, head string) string {
		return `{"action":"` + action + `","number":5,"repository":{"id":1},"pull_request":{"html_url":"u","head":{"sha":"abc","repo":` + head + `}}}`
	}
	merge := func(action, before, source string) string {
		return `{"project":{"id":1},"object_attributes":{"iid":5,"action":"` + action + `","oldrev":"` + before + `","url":"u","source_project_id":` + source + `,"target_project_id":1,"last_commit":{"id":"abc"}}}`
	}
	open := Event{Kind: "open", Repository: 1, Number: 5, Commit: "abc", URL: "u"}
	fork, closed, nothing := open, open, open
	fork.Fork, closed.Kind, nothing.Kind = true, "close", ""
	pushed := Event{Kind: "push", Repository: 1, Branch: "a/b"}
	for _, test := range []struct {
		provider, event, body string
		want                  Event
	}{
		{GitHub, "push", `{"ref":"refs/heads/a/b","after":"abc","repository":{"id":1}}`, pushed},
		{GitHub, "push", `{"ref":"refs/tags/v1","after":"abc","repository":{"id":1}}`, Event{}},
		{GitHub, "push", `{"ref":"refs/heads/a/b","after":"0000","repository":{"id":1}}`, Event{}},
		{GitHub, "ping", `not json`, Event{}},
		{GitHub, "pull_request", pull("synchronize", `{"id":1}`), open},
		{GitHub, "pull_request", pull("opened", `{"id":2}`), fork},
		{GitHub, "pull_request", pull("opened", `null`), fork},
		{GitHub, "pull_request", pull("closed", `{"id":1}`), closed},
		{GitHub, "pull_request", pull("labeled", `{"id":1}`), nothing},
		{Gitea, "pull_request", pull("synchronized", `{"id":1}`), open},
		{GitLab, "Push Hook", `{"ref":"refs/heads/a/b","after":"abc","project":{"id":1}}`, pushed},
		{GitLab, "Tag Push Hook", `{"ref":"refs/tags/v1"}`, Event{}},
		{GitLab, "Merge Request Hook", merge("open", "", "1"), open},
		{GitLab, "Merge Request Hook", merge("update", "old", "1"), open},
		{GitLab, "Merge Request Hook", merge("update", "", "1"), nothing},
		{GitLab, "Merge Request Hook", merge("open", "", "2"), fork},
		{GitLab, "Merge Request Hook", merge("merge", "", "1"), closed},
	} {
		header := http.Header{}
		header.Set(map[string]string{GitHub: "X-GitHub-Event", Gitea: "X-Gitea-Event", GitLab: "X-Gitlab-Event"}[test.provider], test.event)
		if got, err := Parse(test.provider, header, []byte(test.body)); err != nil || got != test.want {
			t.Errorf("%s %s %s\n got %+v, %v\nwant %+v", test.provider, test.event, test.body, got, err, test.want)
		}
	}
}

// Asking for less is the point of an App: a new permission needs a reason in ADR-012.
func TestTheAppCannotChangeTheCode(t *testing.T) {
	permissions := Manifest("Norix", "https://panel.example.com", "https://panel.example.com/hooks/git/1")["default_permissions"].(map[string]string)
	if len(permissions) != 3 || permissions["contents"] != "read" || permissions["metadata"] != "read" || permissions["pull_requests"] != "write" {
		t.Fatalf("permissions = %v", permissions)
	}
}
