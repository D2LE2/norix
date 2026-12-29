package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func checkout(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "src")
	for path, text := range map[string]string{"secret": "x", "src/api/Dockerfile": "FROM scratch"} {
		full := filepath.Join(base, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"Dockerfile": "../secret", "inside": "api/Dockerfile"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFilesStayInTheRepository(t *testing.T) {
	dir := checkout(t)
	for _, path := range []string{"api/Dockerfile", "inside"} {
		if data, err := ReadFile(dir, path); err != nil || string(data) != "FROM scratch" {
			t.Errorf("%s: %q %v", path, data, err)
		}
	}
	for _, path := range []string{"/etc/passwd", "../secret", "api/../../secret", "Dockerfile"} {
		if data, err := ReadFile(dir, path); !errors.Is(err, ErrOutside) {
			t.Errorf("%s: read %q, %v", path, data, err)
		}
	}
	if err := WriteFile(dir, "Dockerfile", []byte("changed")); err == nil {
		t.Error("wrote through a link")
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "../secret")); string(data) != "x" {
		t.Errorf("the other file has %q", data)
	}
}

func TestComposeBuildUsesOnlyTheRepository(t *testing.T) {
	dir := checkout(t)
	check := func(build string) error {
		build = strings.ReplaceAll(build, "DIR", dir)
		return CheckComposeBuild(dir, fmt.Appendf(nil, `{"services":{"web":{"build":%s}},
			"secrets":{"key":{"file":"/etc/shadow"},"env":{"environment":"TOKEN"}}}`, build), "web")
	}
	for _, build := range []string{`null`, `{"context":"DIR/api","dockerfile":"Dockerfile"}`, `{"context":"https://github.com/a/b.git"}`} {
		if err := check(build); err != nil {
			t.Errorf("%s: %v", build, err)
		}
	}
	for _, build := range []string{
		`{"context":"/"}`,
		`{"context":"DIR","dockerfile":"Dockerfile"}`,
		`{"context":"DIR","dockerfile":"/etc/passwd"}`,
		`{"context":"DIR","additional_contexts":{"host":"/etc"}}`,
		`{"context":"DIR","secrets":[{"source":"key"}]}`,
		`{"context":"DIR","secrets":[{"source":"env"}]}`,
		`{"context":"DIR","cache_to":["type=local,dest=/etc"]}`,
	} {
		if err := check(build); err == nil {
			t.Errorf("%s was accepted", build)
		}
	}
}

func TestCheckoutGetsWhatWasAsked(t *testing.T) {
	base := t.TempDir()
	script := `git init -q -b trunk repo && cd repo && git config user.name t && git config user.email t@example.com
		git config uploadpack.allowAnySHA1InWant true
		save() { echo "$1" > version && git add . && git commit -qm "$1"; }
		save default && git tag v1 && git checkout -qb feature && save pull-request && git rev-parse HEAD
		save newer && git checkout -q trunk`
	cmd := exec.Command("sh", "-ec", script)
	cmd.Dir = base
	made, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	commit, url := strings.TrimSpace(string(made)), "file://"+filepath.Join(base, "repo")
	for ref, want := range map[string]string{commit: "pull-request", "feature": "newer", "v1": "default", "main": "default", "": "default",
		"mian": "", "--upload-pack=x": ""} {
		dir := filepath.Join(t.TempDir(), "src")
		out, err := checkoutWith(context.Background(), []string{"-c", "protocol.file.allow=always"}, url, ref, dir)
		got, _ := os.ReadFile(filepath.Join(dir, "version"))
		if strings.TrimSpace(string(got)) != want || (err != nil) != (want == "") {
			t.Errorf("%q: got %q, %v: %s", ref, got, err, out)
		}
	}
	if out, err := Checkout(context.Background(), url, "v1", filepath.Join(base, "src")); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("another protocol: %v: %s", err, out)
	}
	if out, err := checkoutWith(context.Background(), protocols, url, "v1", filepath.Join(base, "src")); err == nil || !strings.Contains(out, "not allowed") {
		t.Errorf("another protocol, in git: %v: %s", err, out)
	}
}

// #678: a server that Norix checked sends git to another one, which is private.
func TestCheckoutDoesNotFollowToAPrivateAddress(t *testing.T) {
	reached := 0
	private := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	defer private.Close()
	public := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, private.URL+r.URL.String(), http.StatusFound)
	}))
	defer public.Close()
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "localhost")
	address := strings.Replace(public.URL, "127.0.0.1", "localhost", 1) + "/a/b.git"
	// Git alone does follow it.
	_, _ = checkoutWith(context.Background(), protocols, address, "v1", filepath.Join(t.TempDir(), "src"))
	if reached == 0 {
		t.Fatal("this test proves nothing: git did not follow the redirect")
	}
	reached = 0
	if out, err := Checkout(context.Background(), address, "v1", filepath.Join(t.TempDir(), "src")); err == nil || reached != 0 {
		t.Errorf("reached the private server %d times: %v %s", reached, err, out)
	}
}
