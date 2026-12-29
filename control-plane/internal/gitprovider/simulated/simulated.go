// Package simulated is a GitHub, a GitLab and a Gitea for the tests, with the parts of their API that Norix
// uses. There are no real accounts in CI (#327).
package simulated

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	// Key is the one that GitLab and Gitea accept.
	Key = "key-of-the-account"
	// WebhookSecret is the one of the GitHub App.
	WebhookSecret = "secret-of-the-app"
	// InstallationToken is what the App gets.
	InstallationToken = "ghs_token"
)

type Provider struct {
	URL string
	// SSH is the address of its SSH server for the private repositories.
	SSH string
	mu  sync.Mutex
	// Calls has each change, as "METHOD path body".
	calls []string
	// Installed: the person has chosen the repositories.
	installed bool
}

func (p *Provider) Install() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.installed = true
}

// Calls returns what changed since the last time.
func (p *Provider) Calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	calls := p.calls
	p.calls = nil
	return calls
}

// Called says if a change that starts like this was made, and returns it.
func Called(calls []string, start string) string {
	if i := slices.IndexFunc(calls, func(call string) bool { return strings.HasPrefix(call, start) }); i >= 0 {
		return calls[i]
	}
	return ""
}

func New(t *testing.T) *Provider {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyText := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)}))
	p := &Provider{}
	mux := http.NewServeMux()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 64<<10)
		n, _ := r.Body.Read(body)
		if r.Method != http.MethodGet {
			p.mu.Lock()
			p.calls = append(p.calls, fmt.Sprintf("%s %s %s", r.Method, r.URL.Path, body[:n]))
			p.mu.Unlock()
		}
		bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		allowed := bearer == Key
		if path, github := strings.CutPrefix(r.URL.Path, "/github"); github {
			switch {
			case strings.HasPrefix(path, "/app-manifests/"):
				allowed = true
			case strings.HasPrefix(path, "/app/"):
				allowed = validJWT(bearer, &private.PublicKey)
			default:
				allowed = bearer == InstallationToken
			}
		}
		if !allowed {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	p.URL, p.SSH = server.URL, "ssh://git@"+serveSSH(t)
	answer := func(body any) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(body) }
	}
	like := func(id int64, name string, private bool) map[string]any {
		return map[string]any{"id": id, "full_name": name, "private": private, "default_branch": "main", "clone_url": "https://git.test/" + name + ".git", "ssh_url": p.SSH + "/" + name + ".git"}
	}
	lab := func(id int64, name, visibility string) map[string]any {
		return map[string]any{"id": id, "path_with_namespace": name, "visibility": visibility, "default_branch": "main", "http_url_to_repo": "https://git.test/" + name + ".git", "ssh_url_to_repo": p.SSH + "/" + name + ".git"}
	}
	branches := []map[string]string{{"name": "dev"}, {"name": "main"}}

	mux.HandleFunc("POST /github/app-manifests/{code}/conversions", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("code") != "good" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answer(map[string]any{"id": 7, "slug": "norix-test", "pem": keyText, "webhook_secret": WebhookSecret, "client_secret": "not-used", "owner": map[string]string{"login": "acme"}})(w, r)
	})
	mux.HandleFunc("GET /github/app/installations", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.installed {
			answer([]any{})(w, r)
			return
		}
		answer([]any{map[string]any{"id": 70, "account": map[string]string{"login": "acme"}}})(w, r)
	})
	mux.HandleFunc("POST /github/app/installations/70/access_tokens", answer(map[string]string{"token": InstallationToken}))
	mux.HandleFunc("DELETE /github/app/installations/70", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /github/installation/repositories", answer(map[string]any{"total_count": 2, "repositories": []any{like(1, "acme/web", true), like(2, "acme/docs", false)}}))
	mux.HandleFunc("GET /github/repositories/1", answer(like(1, "acme/web", true)))
	mux.HandleFunc("GET /github/repositories/2", answer(like(2, "acme/docs", false)))

	mux.HandleFunc("GET /api/v1/user", answer(map[string]string{"login": "ana"}))
	mux.HandleFunc("GET /api/v1/user/repos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Total-Count", "2")
		answer([]any{like(1, "acme/web", true), like(2, "acme/docs", false)})(w, r)
	})
	mux.HandleFunc("GET /api/v1/repositories/1", answer(like(1, "acme/web", true)))
	mux.HandleFunc("GET /api/v1/repositories/2", answer(like(2, "acme/docs", false)))
	for _, api := range []string{"/github", "/api/v1"} {
		mux.HandleFunc("GET "+api+"/repos/acme/{name}/branches", answer(branches))
		mux.HandleFunc("POST "+api+"/repos/acme/{name}/issues/{number}/comments", answer(map[string]int{"id": 900}))
		mux.HandleFunc("PATCH "+api+"/repos/acme/{name}/issues/comments/{id}", answer(map[string]int{"id": 900}))
	}
	mux.HandleFunc("POST /api/v1/repos/acme/{name}/keys", answer(map[string]int{"id": 500}))
	mux.HandleFunc("DELETE /api/v1/repos/acme/{name}/keys/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	hooks := func(base string) {
		var saved []any
		mux.HandleFunc("GET "+base, func(w http.ResponseWriter, r *http.Request) { answer(append([]any{}, saved...))(w, r) })
		mux.HandleFunc("POST "+base, func(w http.ResponseWriter, r *http.Request) {
			// The body was read before: the test looks at it in Calls.
			last := p.last()
			var in map[string]any
			_ = json.Unmarshal([]byte(last[strings.Index(last, "{"):]), &in)
			in["id"] = 300
			saved = append(saved, in)
			answer(in)(w, r)
		})
		mux.HandleFunc("DELETE "+base+"/300", func(w http.ResponseWriter, _ *http.Request) { saved = nil; w.WriteHeader(http.StatusNoContent) })
	}
	hooks("/api/v1/repos/acme/web/hooks")
	hooks("/api/v4/projects/1/hooks")

	mux.HandleFunc("GET /api/v4/user", answer(map[string]string{"username": "ana"}))
	mux.HandleFunc("GET /api/v4/projects", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Total", "2")
		answer([]any{lab(1, "acme/group/web", "private"), lab(2, "acme/docs", "public")})(w, r)
	})
	mux.HandleFunc("GET /api/v4/projects/1", answer(lab(1, "acme/group/web", "private")))
	mux.HandleFunc("GET /api/v4/projects/1/repository/branches", answer(branches))
	mux.HandleFunc("POST /api/v4/projects/1/deploy_keys", answer(map[string]int{"id": 500}))
	mux.HandleFunc("DELETE /api/v4/projects/1/deploy_keys/500", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /api/v4/projects/1/merge_requests/{number}/notes", answer(map[string]int{"id": 900}))
	mux.HandleFunc("PUT /api/v4/projects/1/merge_requests/{number}/notes/900", answer(map[string]int{"id": 900}))
	return p
}

func (p *Provider) last() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[len(p.calls)-1]
}
