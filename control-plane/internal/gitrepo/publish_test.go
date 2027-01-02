package gitrepo

import (
	"archive/tar"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A repository with one commit, and the way to it without the network.
func origin(t *testing.T) (address, commit string, open func() repo) {
	t.Helper()
	address = filepath.Join(t.TempDir(), "origin")
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "--quiet", "-b", "main", address)
	for name, text := range map[string]string{"README.md": "hello\n", "src/a b.txt": "one\ntwo\n", ".gitignore": "node_modules\n", "old": "old\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(address, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(address, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("-C", address, "add", ".")
	run("-C", address, "commit", "--quiet", "-m", "first")
	run("-C", address, "config", "uploadpack.allowAnySHA1InWant", "true")
	return address, run("-C", address, "rev-parse", "HEAD"), func() repo {
		r, err := openWith(t.Context(), []string{"-c", "protocol.file.allow=always"}, "file://"+address, "", filepath.Join(t.TempDir(), "work"))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

func packed(t *testing.T, entries ...tar.Header) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	to := tar.NewWriter(&out)
	for _, entry := range entries {
		text := entry.Linkname
		if entry.Typeflag == tar.TypeReg {
			entry.Linkname, entry.Size = "", int64(len(text))
		}
		if entry.Mode == 0 {
			entry.Mode = 0o644
		}
		if err := to.WriteHeader(&entry); err != nil {
			t.Fatal(err)
		}
		if entry.Typeflag == tar.TypeReg {
			_, _ = to.Write([]byte(text))
		}
	}
	_ = to.Close()
	return &out
}

func TestCloneAndPublish(t *testing.T) {
	address, commit, open := origin(t)
	git := func(args ...string) string {
		out, _ := exec.Command("git", append([]string{"-C", address}, args...)...).CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	work := open()
	got, err := work.clone(t.Context(), "https://git.example.com/acme/web.git", "main")
	if err != nil || got != commit {
		t.Fatalf("clone: %s %v", got, err)
	}
	config, _ := os.ReadFile(filepath.Join(work.dir, ".git", "config"))
	if !strings.Contains(string(config), "https://git.example.com/acme/web.git") || strings.Contains(string(config), address) {
		t.Errorf("its origin: %s", config)
	}
	if _, err := open().clone(t.Context(), "https://x", "nothing"); err == nil {
		t.Error("a branch that does not exist")
	}

	file := func(name, text string) tar.Header {
		return tar.Header{Typeflag: tar.TypeReg, Name: name, Linkname: text}
	}
	patch, err := open().patchOfFolder(t.Context(), commit, packed(t,
		file("./README.md", "hello\nworld\n"), file("src/a b.txt", "one\ntwo\n"), file("new.sh", "#!/bin/sh\n"), file(".gitignore", "node_modules\n"),
		file("node_modules/x/index.js", "no"), file(".git/hooks/pre-commit", "no"), file("sub/.GIT/config", "no"), file("../outside", "no"), file("/etc/outside", "no"),
		tar.Header{Typeflag: tar.TypeSymlink, Name: "link", Linkname: "/etc/passwd"}, tar.Header{Typeflag: tar.TypeFifo, Name: "pipe"}))
	if err != nil {
		t.Fatal(err)
	}
	changes, err := Changes(t.Context(), patch)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{"README.md", "changed", 1, 0}, {"link", "added", 1, 0}, {"new.sh", "added", 1, 0}, {"old", "deleted", 0, 1}}
	if !slices.Equal(changes, want) {
		t.Errorf("the changes: %+v\n%s", changes, patch)
	}
	// A file that goes through a link of the same folder does not leave it.
	if _, err := open().patchOfFolder(t.Context(), commit, packed(t, tar.Header{Typeflag: tar.TypeSymlink, Name: "out", Linkname: t.TempDir()}, file("out/escaped", "no"))); err == nil {
		t.Error("a file through a link")
	}

	in := Proposal{Base: commit, Branch: "norix/lab", Message: "Change the README\n\nBecause.", Patch: patch}
	if err := open().publish(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	if shown := git("log", "-1", "--format=%an <%ae>|%s|%b", "norix/lab"); shown != "Norix <norix@localhost>|Change the README|Because." {
		t.Errorf("the commit: %q", shown)
	}
	if parent := git("rev-parse", "norix/lab^"); parent != commit || git("rev-parse", "main") != commit {
		t.Errorf("the branches: %s", git("log", "--all", "--oneline"))
	}
	in.Message = "Another one"
	if err := open().publish(t.Context(), in); err == nil || git("log", "-1", "--format=%s", "norix/lab") != "Change the README" {
		t.Error("a branch that exists changed")
	}
	in.Branch = "main"
	if err := open().publish(t.Context(), in); err == nil || git("rev-parse", "main") != commit {
		t.Errorf("the main branch: %v", err)
	}
	for _, bad := range []string{"", "-x", "a..b", "a b", "refs/../x:main"} {
		in.Branch = bad
		if err := open().publish(t.Context(), in); err == nil {
			t.Errorf("the branch %q", bad)
		}
	}
	in.Branch, in.Patch = "norix/empty", nil
	if err := open().publish(t.Context(), in); !errors.Is(err, ErrNoChanges) {
		t.Errorf("without changes: %v", err)
	}
	for name, bad := range map[string]string{
		"out of the repository": "--- /dev/null\n+++ b/../escaped\n@@ -0,0 +1 @@\n+x\n",
		"in .git":               "diff --git a/.git/hooks/post-checkout b/.git/hooks/post-checkout\nnew file mode 100755\n--- /dev/null\n+++ b/.git/hooks/post-checkout\n@@ -0,0 +1 @@\n+x\n",
		"through a link":        "diff --git a/l b/l\nnew file mode 120000\n--- /dev/null\n+++ b/l\n@@ -0,0 +1 @@\n+/tmp\n\\ No newline at end of file\ndiff --git a/l/x b/l/x\nnew file mode 100644\n--- /dev/null\n+++ b/l/x\n@@ -0,0 +1 @@\n+x\n",
		"not a patch":           "hello",
	} {
		in.Branch, in.Patch = "norix/bad", []byte(bad)
		if err := open().publish(t.Context(), in); err == nil {
			t.Errorf("%s: it was published", name)
		}
	}
}

func TestPackGivesNoOwner(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o755)
	_ = os.Symlink("/etc/passwd", filepath.Join(dir, "link"))
	var out bytes.Buffer
	if err := Pack(dir, &out); err != nil {
		t.Fatal(err)
	}
	in, seen := tar.NewReader(&out), ""
	for head, err := in.Next(); err == nil; head, err = in.Next() {
		seen += head.Name + ">" + head.Linkname + " "
		if head.Uid != 0 || head.Uname != "" {
			t.Errorf("the owner: %+v", head)
		}
	}
	if seen != "a> link>/etc/passwd " {
		t.Errorf("packed: %q", seen)
	}
}

func TestStartsWork(t *testing.T) {
	for name, want := range map[string]bool{".github/workflows/ci.yml": true, ".GitLab-CI.yml": true, "Jenkinsfile": true, "src/.github/x": false, "README.md": false} {
		if StartsWork(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

// A link to .git, and then something through it: git would run a hook of the sandbox here.
func TestNothingGoesThroughALink(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	link := tar.Header{Typeflag: tar.TypeSymlink, Name: "./a", Linkname: ".git"}
	hook := tar.Header{Typeflag: tar.TypeReg, Name: "./a/hooks/post-index-change", Linkname: "#!/bin/sh\ntouch " + marker + "\n", Mode: 0o755}
	inner := tar.Header{Typeflag: tar.TypeSymlink, Name: "./a/commondir", Linkname: "/tmp"}
	_, commit, open := origin(t)
	for name, entries := range map[string][]tar.Header{"the link first": {link, hook}, "the file first": {hook, link}, "a link in a link": {link, inner}} {
		r := open()
		if _, err := r.patchOfFolder(t.Context(), commit, packed(t, entries...)); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Lstat(filepath.Join(r.dir, ".git", "commondir")); err == nil {
			t.Errorf("%s: something is in .git", name)
		}
	}
	// And a hook that is there does not run.
	r := open()
	if err := r.base(t.Context(), commit); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, ".git", "hooks", "post-index-change"), []byte(hook.Linkname), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "new"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.git(t.Context(), nil, "add", "--all"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook ran")
	}
}
