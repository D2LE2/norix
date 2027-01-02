package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/cgi"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// gitServer is a Gitea with one private repository, acme/web, and one that is public, acme/docs. Git itself is real.
type gitServer struct {
	url, key, folder string
	lock             sync.Mutex
	proposed         []map[string]string
}

func newGitServer(t *testing.T) *gitServer {
	certificate := os.Getenv("NORIX_TEST_GIT_CERTIFICATE")
	backend, err := exec.Command("git", "--exec-path").Output()
	if certificate == "" || err != nil {
		t.Skip("NORIX_TEST_GIT_CERTIFICATE and git are needed: run test/smoke/sandboxes.sh")
	}
	g := &gitServer{key: "the-key-of-the-account", folder: t.TempDir()}
	for _, name := range []string{"web", "docs"} {
		work := filepath.Join(t.TempDir(), name)
		for _, command := range [][]string{
			{"git", "init", "--quiet", "-b", "main", work},
			{"sh", "-c", "cd " + work + " && mkdir src .github && echo hello >README.md && echo 'print(1)' >src/app.py && printf 'node_modules\\n' >.gitignore && git add . && git -c user.name=a -c user.email=a@example.com commit --quiet -m first"},
			{"git", "clone", "--quiet", "--bare", work, filepath.Join(g.folder, "acme", name+".git")},
			{"git", "-C", filepath.Join(g.folder, "acme", name+".git"), "config", "http.receivepack", "true"},
			{"git", "-C", filepath.Join(g.folder, "acme", name+".git"), "config", "uploadpack.allowAnySHA1InWant", "true"},
		} {
			if out, err := exec.Command(command[0], command[1:]...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", command, out)
			}
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g.url = "https://" + listener.Addr().String()
	answer := func(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
	like := func(id int, name string, private bool) object {
		return object{"id": id, "full_name": name, "private": private, "default_branch": "main", "clone_url": g.url + "/" + name + ".git", "ssh_url": "ssh://git@127.0.0.1:1/" + name + ".git"}
	}
	mux := http.NewServeMux()
	api := func(path string, serve http.HandlerFunc) {
		method, path, _ := strings.Cut(path, " ")
		mux.HandleFunc(method+" /api/v1"+path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+g.key {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			serve(w, r)
		})
	}
	api("GET /user", func(w http.ResponseWriter, _ *http.Request) { answer(w, object{"login": "ana"}) })
	api("GET /user/repos", func(w http.ResponseWriter, _ *http.Request) { answer(w, []object{like(1, "acme/web", true)}) })
	api("GET /repositories/1", func(w http.ResponseWriter, _ *http.Request) { answer(w, like(1, "acme/web", true)) })
	api("GET /repos/acme/web/branches", func(w http.ResponseWriter, _ *http.Request) { answer(w, []object{{"name": "main"}}) })
	api("POST /repos/acme/web/pulls", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		g.lock.Lock()
		defer g.lock.Unlock()
		g.proposed = append(g.proposed, in)
		answer(w, object{"number": 7, "html_url": g.url + "/acme/web/pulls/7"})
	})
	files := &cgi.Handler{Path: strings.TrimSpace(string(backend)) + "/git-http-backend", Env: []string{"GIT_PROJECT_ROOT=" + g.folder, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=ana"}}
	mux.HandleFunc("/acme/", func(w http.ResponseWriter, r *http.Request) {
		_, password, _ := r.BasicAuth()
		writes := strings.Contains(r.URL.RawQuery, "receive-pack") || strings.HasSuffix(r.URL.Path, "receive-pack")
		if password != g.key && (writes || !strings.HasPrefix(r.URL.Path, "/acme/docs")) {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		files.ServeHTTP(w, r)
	})
	server := &http.Server{Handler: mux}
	go func() { _ = server.ServeTLS(listener, certificate, os.Getenv("NORIX_TEST_GIT_KEY")) }()
	t.Cleanup(func() { _ = server.Close() })
	return g
}

func (g *gitServer) git(args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", filepath.Join(g.folder, "acme", "web.git")}, args...)...).CombinedOutput()
	return strings.TrimSpace(fmt.Sprint(string(out), map[bool]string{true: "", false: fmt.Sprint(err)}[err == nil]))
}

// The code of a repository comes without a key, and goes back as a pull request (#492).
func TestLiveSandboxGit(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		g := newGitServer(t)
		refused := func(git object, want string) {
			s.Helper()
			name := fmt.Sprint("bad-", s.tier)
			if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": name, "isolation": tierIsolation[s.tier], "git": git}); !strings.Contains(problem, want) {
				t.Errorf("%v: %q", git, problem)
			}
			for _, one := range s.list("ListSandboxes", "sandboxes") {
				if one["name"] == name && one["state"] != "SANDBOX_STATE_DELETED" {
					t.Errorf("a sandbox without its code stays: %v", one)
				}
			}
		}
		refused(object{"repository": "acme/web"}, "connect it there")
		refused(object{"repository": "https://10.0.0.1/acme/web"}, "cannot be used")
		refused(object{"repository": "https://ana:key@example.com/acme/web"}, "without a key")
		refused(object{"repository": "http://127.0.0.1/acme/web"}, "without a key")
		refused(object{"repository": g.url + "/acme/web"}, "could not be downloaded")
		refused(object{"repository": g.url + "/acme/docs", "ref": "nothing"}, "could not get nothing")
		refused(object{"repository": g.url + "/acme/docs", "path": "/root/../etc"}, "folder of the code")

		data, _ := json.Marshal(object{"provider": "gitea", "address": g.url, "key": g.key})
		response := s.request("POST", "/api/git/connections", bytes.NewReader(data))
		var connected struct{ ID string }
		_ = json.NewDecoder(response.Body).Decode(&connected)
		response.Body.Close()
		if connected.ID == "" {
			t.Fatalf("the account: %d", response.StatusCode)
		}
		defer func() { s.request("DELETE", "/api/git/connections/"+connected.ID, nil).Body.Close() }()

		s.create(object{"git": object{"repository": "acme/web"}, "egressMode": "deny"})
		made := s.do("GetSandbox", object{})["sandbox"].(object)["git"].(object)
		if made["path"] != "/root/web" || made["connected"] != true || made["ref"] != "main" || made["commit"] != g.git("rev-parse", "main") {
			t.Errorf("its code: %v", made)
		}
		if got := s.sh("cat /root/web/README.md /root/web/src/app.py"); got != "hello\nprint(1)" {
			t.Errorf("the files: %q", got)
		}
		// As it is, and as the header of git has it. The search does not find itself.
		key64 := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + g.key))
		words := "the-key-of-the[-]account|" + key64[:30] + "[" + key64[30:31] + "]|extraHeade[r]"
		if got := s.sh("(env; cat /proc/*/environ /proc/*/cmdline; cat $(find /root /tmp /etc /home -type f)) 2>/dev/null | grep -acE '" + words + "'"); got != "0" {
			t.Errorf("a key is inside: %q", got)
		}
		if got := s.do("GetSandboxDiff", object{}); got["files"] != nil {
			t.Errorf("without changes: %v", got)
		}
		if _, problem := s.call("OpenSandboxPullRequest", object{"title": "Nothing"}); !strings.Contains(problem, "did not change") {
			t.Errorf("nothing to propose: %q", problem)
		}

		// The image has no git: the panel compares the files.
		s.sh("cd /root/web && echo world >>README.md && echo new >'a file' && rm src/app.py && mkdir -p node_modules .git/hooks && echo x >node_modules/x && echo 'touch /tmp/hacked' >.git/hooks/pre-commit")
		changed := func() string {
			s.Helper()
			diff, shown := s.do("GetSandboxDiff", object{}), ""
			for _, one := range diff["files"].([]any) {
				it := one.(object)
				shown += fmt.Sprintf("%v %v +%v -%v; ", it["state"], it["path"], it["additions"], it["deletions"])
			}
			return shown
		}
		const want = "changed README.md +1 -<nil>; added a file +1 -<nil>; deleted src/app.py +<nil> -1; "
		if got := changed(); got != want {
			t.Errorf("the changes: %q", got)
		}
		opened := s.do("OpenSandboxPullRequest", object{"title": "Say hello to the world", "description": "And more", "branch": "norix/hello"})
		if opened["number"] != "7" || opened["url"] != g.url+"/acme/web/pulls/7" {
			t.Errorf("the pull request: %v", opened)
		}
		if got := g.git("log", "-1", "--format=%s|%an|%b", "norix/hello"); got != "Say hello to the world|Norix|And more" || g.git("show", "norix/hello:README.md") != "hello\nworld" {
			t.Errorf("the branch: %q", got)
		}
		if g.git("rev-parse", "main") != made["commit"] || len(g.proposed) != 1 || g.proposed[0]["head"] != "norix/hello" || g.proposed[0]["base"] != "main" {
			t.Errorf("what was proposed: %v", g.proposed)
		}
		for _, branch := range []string{"main", "norix/hello", "a..b"} {
			if _, problem := s.call("OpenSandboxPullRequest", object{"title": "Another one", "branch": branch}); problem == "" {
				t.Errorf("the branch %s changed", branch)
			}
		}
		s.sh("cd /root/web && mkdir -p .github/workflows && echo 'on: push' >.github/workflows/x.yml")
		if _, problem := s.call("OpenSandboxPullRequest", object{"title": "CI"}); !strings.Contains(problem, ".github/workflows/x.yml") {
			t.Errorf("something that starts alone: %q", problem)
		}
		if opened := s.do("OpenSandboxPullRequest", object{"title": "CI", "allowWork": true}); !strings.HasPrefix(fmt.Sprint(opened["branch"]), "norix/live-") {
			t.Errorf("with permission: %v", opened)
		}

		// A public one, in an image with git: what the program commits is a change too.
		project, name := os.Getenv("NORIX_SANDBOX_PROJECT"), fmt.Sprint("git-", s.tier)
		template := s.do("BuildSandboxTemplate", object{"projectId": project, "name": name, "base": "image:alpine/git:v2.47.2", "memoryMb": 256, "isolation": tierIsolation[s.tier], "egressMode": "deny"})["template"].(object)["id"]
		for range 300 {
			if s.do("GetSandboxTemplate", object{"id": template})["template"].(object)["state"] != "building" {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		defer s.call("DeleteSandboxTemplate", object{"projectId": project, "name": name})
		s.create(object{"git": object{"repository": g.url + "/acme/docs", "path": "/srv/docs"}, "template": name, "egressMode": "deny"})
		if got := s.sh("cd /srv/docs && git -c safe.directory='*' log --format=%s && git -c safe.directory='*' remote get-url origin"); got != "first\n"+g.url+"/acme/docs" {
			t.Errorf("its git: %q", got)
		}
		s.sh("cd /srv/docs && git config --global --add safe.directory '*' && git config --global user.name x && git config --global user.email x@example.com && echo more >>README.md && git commit --quiet -am second && echo loose >loose")
		if got := changed(); got != "changed README.md +1 -<nil>; added loose +1 -<nil>; " {
			t.Errorf("the changes with git: %q", got)
		}
		if got := s.exec(nil, "sh", "-c", "cd /srv/docs && git push origin HEAD:refs/heads/x"); got.code == 0 {
			t.Error("the sandbox sent a branch")
		}
		if _, problem := s.call("OpenSandboxPullRequest", object{"title": "No account"}); !strings.Contains(problem, "connect the account") {
			t.Errorf("without an account: %q", problem)
		}
	})
}
