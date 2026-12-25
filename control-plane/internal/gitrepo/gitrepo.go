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
	"strings"
)

// ErrOutside means that a path leaves the repository.
var ErrOutside = errors.New("path outside repository")

// Clone returns the command that clones the last commit of ref, or of the default branch when ref
// is empty. Validate the URL with gitssrf first.
func Clone(ctx context.Context, url, ref, dir string) *exec.Cmd {
	args := []string{
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always",
		"clone", "--depth", "1",
	}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	cmd := exec.CommandContext(ctx, "git", append(args, "--", url, dir)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return cmd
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
