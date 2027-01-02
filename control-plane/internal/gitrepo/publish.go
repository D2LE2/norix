package gitrepo

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

// A repository for a sandbox, and what the sandbox changed in it (#492). What comes from a sandbox was written by a
// program that nobody trusts: here it is only text that git applies, or files in a folder, and it never chooses the
// configuration of git, a hook or a place out of the repository.

const (
	// MostPatch is what a person can look at, and more.
	MostPatch = 10 << 20
	mostFiles = 50_000
	// MostFolder is what comes from a sandbox without git.
	MostFolder = 100 << 20
)

var (
	ErrNoChanges = errors.New("nothing changed")
	ErrTooLarge  = fmt.Errorf("the changes have more than %d MB", MostPatch>>20)
)

// Remote is a repository, and the header that opens it. The header goes in the environment of git: the arguments of a
// program are for every process of the server to see.
type Remote struct{ URL, Authorization string }

type repo struct {
	dir     string
	options []string
	env     []string
}

func (r repo) git(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
	// Nothing of a repository runs here, also if a file got where it should not.
	command := exec.CommandContext(ctx, "git", slices.Concat(r.options, []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-C", r.dir}, args)...)
	command.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), r.env...)
	command.Stdin = input
	var out, problem bytes.Buffer
	command.Stdout, command.Stderr = &out, &problem
	if err := command.Run(); err != nil {
		text := strings.TrimSpace(problem.String())
		return out.Bytes(), fmt.Errorf("%s: %w", text[max(0, len(text)-500):], err)
	}
	return out.Bytes(), nil
}

func open(ctx context.Context, remote Remote, dir string) (repo, error) {
	address, options, err := gitssrf.PolicyFromEnv().GitRemote(ctx, remote.URL)
	if err != nil {
		return repo{}, err
	}
	if remote.Authorization != "" && !sameHost(address, remote.URL) {
		return repo{}, errors.New("the repository moved to another server: connect that one")
	}
	return openWith(ctx, append(options, protocols...), address, remote.Authorization, dir)
}

func sameHost(one, other string) bool {
	a, err := url.Parse(one)
	b, err2 := url.Parse(other)
	return err == nil && err2 == nil && a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host)
}

func openWith(ctx context.Context, options []string, address, authorization, dir string) (repo, error) {
	r := repo{dir: dir, options: options}
	if authorization != "" {
		r.env = []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: " + authorization}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return r, err
	}
	if _, err := r.git(ctx, nil, "init", "--quiet"); err != nil {
		return r, err
	}
	_, err := r.git(ctx, nil, "remote", "add", "--", "origin", address)
	return r, err
}

// Clone leaves in dir the files of a branch, a tag or a commit, with its last commit and a branch to work in. Its
// origin is the address without a key. It returns the commit.
func Clone(ctx context.Context, remote Remote, ref, dir string) (commit string, err error) {
	r, err := open(ctx, remote, dir)
	if err != nil {
		return "", err
	}
	return r.clone(ctx, remote.URL, ref)
}

func (r repo) clone(ctx context.Context, address, ref string) (string, error) {
	if _, err := r.git(ctx, nil, "fetch", "--quiet", "--depth", "1", "--no-tags", "--", "origin", ref); err != nil {
		return "", fmt.Errorf("could not get %s: %w", ref, err)
	}
	branch := "work"
	if _, err := r.git(ctx, nil, "check-ref-format", "--branch", ref); err == nil && !isCommit(ref) {
		branch = ref
	}
	if _, err := r.git(ctx, nil, "checkout", "--quiet", "-B", branch, "FETCH_HEAD"); err != nil {
		return "", err
	}
	if _, err := r.git(ctx, nil, "remote", "set-url", "origin", address); err != nil {
		return "", err
	}
	_ = os.Remove(filepath.Join(r.dir, ".git", "FETCH_HEAD"))
	out, err := r.git(ctx, nil, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

func isCommit(ref string) bool {
	return len(ref) >= 7 && len(ref) <= 64 && strings.Trim(ref, "0123456789abcdef") == ""
}

// Pack writes a folder as a tar, with its owner as root.
func Pack(dir string, to io.Writer) error {
	out := tar.NewWriter(to)
	err := filepath.WalkDir(dir, func(place string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, place)
		if err != nil || name == "." {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			if link, err = os.Readlink(place); err != nil {
				return err
			}
		}
		head, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		head.Name, head.Uid, head.Gid, head.Uname, head.Gname = filepath.ToSlash(name), 0, 0, "", ""
		if info.IsDir() {
			head.Name += "/"
		}
		if err := out.WriteHeader(head); err != nil || !info.Mode().IsRegular() {
			return err
		}
		file, err := os.Open(place)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(out, file)
		return err
	})
	return errors.Join(err, out.Close())
}

// PatchOfFolder compares a tar of the files of a sandbox with the commit that they came from. It is for a sandbox
// without git.
func PatchOfFolder(ctx context.Context, remote Remote, commit, dir string, files io.Reader) ([]byte, error) {
	r, err := open(ctx, remote, dir)
	if err != nil {
		return nil, err
	}
	return r.patchOfFolder(ctx, commit, files)
}

func (r repo) base(ctx context.Context, commit string) error {
	if !isCommit(commit) {
		return fmt.Errorf("%q is not a commit", commit)
	}
	if _, err := r.git(ctx, nil, "fetch", "--quiet", "--depth", "1", "--no-tags", "--", "origin", commit); err != nil {
		return fmt.Errorf("the commit that the sandbox started from is not in the repository any more: %w", err)
	}
	_, err := r.git(ctx, nil, "checkout", "--quiet", "--detach", "FETCH_HEAD")
	return err
}

func (r repo) patchOfFolder(ctx context.Context, commit string, files io.Reader) ([]byte, error) {
	if err := r.base(ctx, commit); err != nil {
		return nil, err
	}
	if err := replaceFiles(r.dir, files); err != nil {
		return nil, err
	}
	if _, err := r.git(ctx, nil, "add", "--all"); err != nil {
		return nil, err
	}
	patch, err := r.git(ctx, nil, "diff", "--cached", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames")
	if err == nil && len(patch) > MostPatch {
		err = ErrTooLarge
	}
	return patch, err
}

// replaceFiles puts the files of a tar in the place of the ones of a repository. Nothing can leave the folder, or be in
// its .git. The links come after all the files, and nothing is written through one: it could go to .git.
func replaceFiles(dir string, files io.Reader) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() != ".git" {
			if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	in, count := tar.NewReader(io.LimitReader(files, MostFolder+1)), 0
	var size int64
	links := [][2]string{}
	for {
		head, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("the folder has more than %d MB, or it could not be read: install git in the sandbox (%w)", MostFolder>>20, err)
		}
		name := path.Clean(head.Name)
		if name == "." || !filepath.IsLocal(name) || slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return strings.EqualFold(part, ".git") }) {
			continue
		}
		if count++; count > mostFiles {
			return fmt.Errorf("the folder has more than %d files: install git in the sandbox", mostFiles)
		}
		switch head.Typeflag {
		case tar.TypeReg:
			if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
				return err
			}
			if size += head.Size; size > MostFolder {
				return fmt.Errorf("the folder has more than %d MB: install git in the sandbox", MostFolder>>20)
			}
			mode := os.FileMode(0o644)
			if head.Mode&0o100 != 0 {
				mode = 0o755
			}
			file, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(file, in)
			if err = errors.Join(err, file.Close()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			links = append(links, [2]string{name, head.Linkname})
		}
	}
	for _, link := range links {
		name := link[0]
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if info, err := root.Lstat(parent); err == nil && !info.IsDir() {
				return fmt.Errorf("%s is inside of a link, and a folder cannot have that", name)
			}
		}
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		if err := root.Symlink(link[1], name); err != nil {
			return err
		}
	}
	return nil
}

// Change is what a patch does to one file.
type Change struct {
	Path               string
	State              string // added, deleted or changed
	Additions, Removed int    // -1: it is not text
}

// Changes reads a patch.
func Changes(ctx context.Context, patch []byte) ([]Change, error) {
	if len(patch) == 0 {
		return nil, nil
	}
	dir, err := os.MkdirTemp("", "norix-patch-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	r := repo{dir: dir}
	// Git ignores a patch in a folder that is inside of another repository.
	r.env = []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir)}
	counts, err := r.git(ctx, bytes.NewReader(patch), "apply", "--numstat", "-z", "-")
	if err != nil {
		return nil, fmt.Errorf("the sandbox did not give a patch: %w", err)
	}
	summary, err := r.git(ctx, bytes.NewReader(patch), "apply", "--summary", "-")
	if err != nil {
		return nil, err
	}
	states := map[string]string{}
	for line := range strings.SplitSeq(string(summary), "\n") {
		// " create mode 100644 a b.txt". A name that git quotes is only shown as changed.
		words := strings.SplitN(strings.TrimSpace(line), " ", 4)
		if len(words) == 4 && words[1] == "mode" {
			states[words[3]] = map[string]string{"create": "added", "delete": "deleted"}[words[0]]
		}
	}
	var out []Change
	for record := range strings.SplitSeq(strings.TrimRight(string(counts), "\x00"), "\x00") {
		parts := strings.SplitN(record, "\t", 3)
		if len(parts) != 3 {
			return nil, errors.New("the sandbox did not give a patch")
		}
		one := Change{Path: strings.ToValidUTF8(parts[2], "\uFFFD"), State: states[parts[2]], Additions: -1, Removed: -1}
		if one.State == "" {
			one.State = "changed"
		}
		if n, err := strconv.Atoi(parts[0]); err == nil {
			one.Additions = n
			one.Removed, _ = strconv.Atoi(parts[1])
		}
		out = append(out, one)
	}
	return out, nil
}

// StartsWork says which files run something in the server of the repository as soon as they are in a branch: a program
// that nobody looked at would have its secrets.
func StartsWork(name string) bool {
	name = strings.ToLower(name)
	for _, folder := range []string{".github/", ".gitlab/", ".gitea/", ".forgejo/", ".circleci/", ".buildkite/", ".woodpecker/", ".drone/", ".husky/"} {
		if strings.HasPrefix(name, folder) {
			return true
		}
	}
	return slices.Contains([]string{".gitlab-ci.yml", ".gitlab-ci.yaml", ".travis.yml", ".woodpecker.yml", ".woodpecker.yaml", ".drone.yml", "jenkinsfile", "azure-pipelines.yml", "bitbucket-pipelines.yml", ".gitmodules"}, name)
}

// Proposal is a new branch with one commit.
type Proposal struct {
	Base    string // The commit that the sandbox started from.
	Branch  string
	Message string
	Patch   []byte
}

// Publish makes the branch, which cannot exist. It never changes another one.
func Publish(ctx context.Context, remote Remote, in Proposal, dir string) error {
	r, err := open(ctx, remote, dir)
	if err != nil {
		return err
	}
	return r.publish(ctx, in)
}

func (r repo) publish(ctx context.Context, in Proposal) error {
	if len(in.Patch) == 0 {
		return ErrNoChanges
	}
	if _, err := r.git(ctx, nil, "check-ref-format", "refs/heads/"+in.Branch); err != nil || strings.HasPrefix(in.Branch, "-") {
		return fmt.Errorf("%q cannot be the name of a branch", in.Branch)
	}
	if err := r.base(ctx, in.Base); err != nil {
		return err
	}
	// Git refuses a path that leaves the repository, that is in .git, or that passes through a link.
	if _, err := r.git(ctx, bytes.NewReader(in.Patch), "apply", "--index", "--binary", "--whitespace=nowarn", "-"); err != nil {
		return fmt.Errorf("the changes cannot be applied: %w", err)
	}
	r.env = append(r.env, "GIT_AUTHOR_NAME=Norix", "GIT_AUTHOR_EMAIL=norix@localhost", "GIT_COMMITTER_NAME=Norix", "GIT_COMMITTER_EMAIL=norix@localhost")
	if _, err := r.git(ctx, strings.NewReader(in.Message), "commit", "--quiet", "--no-verify", "--no-gpg-sign", "--cleanup=whitespace", "--file=-"); err != nil {
		return err
	}
	// The empty value says that the branch does not exist.
	if _, err := r.git(ctx, nil, "push", "--quiet", "--force-with-lease=refs/heads/"+in.Branch+":", "origin", "HEAD:refs/heads/"+in.Branch); err != nil {
		return fmt.Errorf("could not send the branch %s: %w", in.Branch, err)
	}
	return nil
}
