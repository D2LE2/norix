// Package gitrepo clones repositories of users and reads their files. A repository can have any
// path and any symbolic link, so nothing in it may reach other files of the server (#374).
package gitrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

// ErrOutside means that a path leaves the repository.
var ErrOutside = errors.New("path outside repository")

var protocols = []string{"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always"}

// Checkout leaves in dir, which must not exist, the files of a branch, a tag or a commit, without its
// history. The output is for the log of the build.
func Checkout(ctx context.Context, url, ref, dir string) (output string, err error) {
	url, options, err := gitssrf.PolicyFromEnv().GitRemote(ctx, url)
	if err != nil {
		return "", err
	}
	return checkoutWith(ctx, append(options, protocols...), url, ref, dir)
}

func checkoutWith(ctx context.Context, config []string, url, ref, dir string) (output string, err error) {
	if ref = strings.TrimSpace(ref); ref == "" {
		ref = "main"
	}
	git := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "git", append(slices.Clone(config), args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.CombinedOutput()
		output += string(out)
		return err
	}
	fetch := func(ref string) error {
		return git("-C", dir, "fetch", "--depth", "1", "--", "origin", ref)
	}
	if err := git("init", "--quiet", "--", dir); err != nil {
		return output, err
	}
	if err := git("-C", dir, "remote", "add", "--", "origin", url); err != nil {
		return output, err
	}
	err = fetch(ref)
	// "main" is what Norix writes when nobody chooses. Any other name is never replaced: the app
	// would run a version that nobody asked for (#350).
	if err != nil && ref == "main" {
		output += "could not get the branch main: trying the default branch\n"
		err = fetch("HEAD")
	}
	if err != nil {
		return output, fmt.Errorf("could not get %s from the repository: %w", ref, err)
	}
	return output, git("-C", dir, "reset", "--hard", "FETCH_HEAD")
}

// Check fails with ErrOutside when path, or what it links to, is not in the repository.
func Check(dir, path string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if !filepath.IsLocal(path) {
		return fmt.Errorf("%w: %s", ErrOutside, path)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil // The caller reports it.
	}
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, real); err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("%w: %s", ErrOutside, path)
	}
	return nil
}

// ReadFile reads a file of the repository.
func ReadFile(dir, path string) ([]byte, error) {
	if err := Check(dir, path); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(path)
}

// WriteFile writes a file in the repository. It never follows a link to another place.
func WriteFile(dir, path string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.WriteFile(path, data, 0o644)
}

// CheckComposeBuild reads the output of `compose config --format json`. A compose file can name any
// folder of the server as the source of an image, or any file as a build secret.
func CheckComposeBuild(dir string, config []byte, service string) error {
	var parsed struct {
		Services map[string]struct {
			Build *struct {
				Context            string            `json:"context"`
				Dockerfile         string            `json:"dockerfile"`
				AdditionalContexts map[string]string `json:"additional_contexts"`
				CacheFrom          []string          `json:"cache_from"`
				CacheTo            []string          `json:"cache_to"`
				Secrets            []struct {
					Source string `json:"source"`
				} `json:"secrets"`
			} `json:"build"`
		} `json:"services"`
		Secrets map[string]struct {
			File        string `json:"file"`
			Environment string `json:"environment"`
		} `json:"secrets"`
	}
	if err := json.Unmarshal(config, &parsed); err != nil {
		return fmt.Errorf("read compose config: %w", err)
	}
	build := parsed.Services[service].Build
	if build == nil {
		return nil
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	inside := func(path string) error {
		if !filepath.IsAbs(path) {
			return Check(root, path)
		}
		for _, base := range []string{root, dir} {
			if rel, err := filepath.Rel(base, path); err == nil && filepath.IsLocal(rel) {
				return Check(root, rel)
			}
		}
		return fmt.Errorf("%w in the build of %s", ErrOutside, service)
	}
	remote := func(source string) bool {
		return strings.Contains(source, "://") || strings.HasPrefix(source, "service:")
	}
	paths := []string{}
	if build.Context != "" && !remote(build.Context) {
		paths = append(paths, build.Context)
		if filepath.IsAbs(build.Dockerfile) {
			paths = append(paths, build.Dockerfile)
		} else if build.Dockerfile != "" {
			paths = append(paths, filepath.Join(build.Context, build.Dockerfile))
		}
	}
	for _, source := range build.AdditionalContexts {
		if !remote(source) {
			paths = append(paths, source)
		}
	}
	for _, secret := range build.Secrets {
		found := parsed.Secrets[secret.Source]
		if found.Environment != "" {
			return fmt.Errorf("build secret %s reads the environment of the server", secret.Source)
		}
		if found.File != "" {
			paths = append(paths, found.File)
		}
	}
	for _, path := range paths {
		if err := inside(path); err != nil {
			return err
		}
	}
	for _, cache := range append(build.CacheFrom, build.CacheTo...) {
		if strings.Contains(cache, "type=local") {
			return errors.New("the build cache cannot use a folder of the server")
		}
	}
	return nil
}
