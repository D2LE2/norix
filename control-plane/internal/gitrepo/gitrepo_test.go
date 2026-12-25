package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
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

func TestCloneRefusesOtherProtocols(t *testing.T) {
	out, err := Clone(context.Background(), "file:///etc", "", filepath.Join(t.TempDir(), "x")).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not allowed") {
		t.Fatalf("%v: %s", err, out)
	}
	args := Clone(context.Background(), "--upload-pack=x", "main", "dir").Args
	if got := args[len(args)-3]; got != "--" {
		t.Fatalf("the URL can be an option: %v", args)
	}
}
