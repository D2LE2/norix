package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
	"github.com/D2LE2/norix/control-plane/internal/gitprovider"
	"github.com/D2LE2/norix/control-plane/internal/gitrepo"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

// The code of a sandbox (#492). The panel talks with the server of the repository, and the sandbox only has files: it
// never has a key, to read or to write.

const sandboxGitTime = 5 * time.Minute

var (
	sandboxGitPath = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,200}$`)
	notInPath      = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	notInBranch    = regexp.MustCompile(`[^a-z0-9._-]+`)
)

// gitSource is a repository, and the account that can open it.
type gitSource struct {
	db.SandboxGit
	connection *db.GitConnection
	repository gitprovider.Repository
}

func gitToProto(git *db.SandboxGit) *paasv1.SandboxGit {
	if git == nil {
		return nil
	}
	return &paasv1.SandboxGit{Repository: git.Name, Url: git.URL, Ref: git.Ref, Commit: git.Commit, Path: git.Path, Connected: git.ConnectionID != ""}
}

// findGit looks for the repository before the sandbox exists.
func (service SandboxService) findGit(ctx context.Context, org string, asked *paasv1.SandboxGitSource) (gitSource, error) {
	written := strings.TrimSpace(asked.GetRepository())
	wanted := strings.TrimSuffix(strings.TrimRight(written, "/"), ".git")
	found := gitSource{SandboxGit: db.SandboxGit{Name: wanted, URL: written, Ref: strings.TrimSpace(asked.GetRef()), Path: asked.GetPath()}}
	if wanted == "" {
		return found, db.SandboxProblemf(db.SandboxInvalid, "the repository is missing: its address, or owner/name of an account of Repositories")
	}
	connections, err := db.ListGitConnections(ctx, service.pool, org)
	if err != nil {
		return found, err
	}
	var problem error
	for _, connection := range connections {
		server, err := connection.Server()
		if err != nil || !connection.Ready {
			continue
		}
		list, _, err := server.Repositories(ctx)
		if err != nil {
			problem = err // Another account can have it.
			continue
		}
		for _, one := range list {
			if strings.EqualFold(one.Name, wanted) || strings.EqualFold(strings.TrimSuffix(one.HTTPS, ".git"), wanted) {
				found.connection, found.repository = &connection, one
				found.ConnectionID, found.RepositoryID, found.Name, found.URL = connection.ID, one.ID, one.Name, one.HTTPS
				if found.Ref == "" {
					found.Ref = one.DefaultBranch
				}
				break
			}
		}
		if found.connection != nil {
			break
		}
	}
	if found.connection == nil {
		if !strings.Contains(wanted, "://") {
			if problem != nil {
				return found, db.SandboxProblemf(db.SandboxNotFound, "%s is not in the accounts of Repositories that answer: %s", wanted, problem)
			}
			return found, db.SandboxProblemf(db.SandboxNotFound, "%s is not in an account of Repositories: connect it there, or write the address of a public one", wanted)
		}
		address, err := url.Parse(wanted)
		if err != nil || address.Scheme != "https" || address.User != nil {
			return found, db.SandboxProblemf(db.SandboxInvalid, "the address of the repository is like https://github.com/acme/web, without a key")
		}
		if err := gitssrf.ValidateGitURL(wanted); err != nil {
			return found, db.SandboxProblemf(db.SandboxInvalid, "this repository cannot be used: %s", err)
		}
		found.Name = strings.Trim(address.Path, "/")
	}
	if found.Ref == "" {
		found.Ref = "HEAD"
	}
	if strings.HasPrefix(found.Ref, "-") || strings.ContainsAny(found.Ref, " :\x00\n") || len(found.Ref) > 250 {
		return found, db.SandboxProblemf(db.SandboxInvalid, "%q is not a branch, a tag or a commit", found.Ref)
	}
	if found.Path == "" {
		found.Path = "/root/" + strings.Trim(notInPath.ReplaceAllString(path.Base(found.Name), "-"), "-.")
	}
	if !sandboxGitPath.MatchString(found.Path) || path.Clean(found.Path) != found.Path || found.Path == "/root" {
		return found, db.SandboxProblemf(db.SandboxInvalid, "the folder of the code is like /root/web")
	}
	return found, nil
}

// withGit runs some work with the way to the repository, and with its API. In GitHub its key is only for this, and ends
// with it.
func (found gitSource) withGit(ctx context.Context, permissions map[string]string, work func(gitrepo.Remote, *gitprovider.Server) error) error {
	remote := gitrepo.Remote{URL: found.URL}
	if found.connection == nil {
		return work(remote, nil)
	}
	with := func(server *gitprovider.Server) (err error) {
		if remote.Authorization, err = server.Authorization(ctx); err != nil {
			return err
		}
		return work(remote, server)
	}
	if found.connection.Provider == gitprovider.GitHub {
		return found.connection.App.Once(ctx, found.RepositoryID, permissions, with)
	}
	server, err := found.connection.Server()
	if err != nil {
		return err
	}
	return with(server)
}

var readCode = map[string]string{"contents": "read"}

func gitFolder() (dir string, remove func(), err error) {
	all, err := os.MkdirTemp("", "norix-sandbox-git-")
	return filepath.Join(all, "code"), func() { _ = os.RemoveAll(all) }, err
}

// putGit leaves the code in a new sandbox.
func (service SandboxService) putGit(ctx context.Context, item db.Sandbox, found gitSource) (db.Sandbox, error) {
	ctx, cancel := context.WithTimeout(ctx, sandboxGitTime)
	defer cancel()
	dir, remove, err := gitFolder()
	if err != nil {
		return item, err
	}
	defer remove()
	if err := found.withGit(ctx, readCode, func(remote gitrepo.Remote, _ *gitprovider.Server) (err error) {
		found.Commit, err = gitrepo.Clone(ctx, remote, found.Ref, dir)
		return err
	}); err != nil {
		return item, db.SandboxProblemf(db.SandboxStart, "the repository %s could not be downloaded: %s", found.Name, gitReason(err))
	}
	stream, err := openSandbox(ctx, service.pool, item, sandboxOperation{
		Op: "exec", Command: []string{"/bin/sh", "-c", `mkdir -p "$1" && [ -z "$(ls -A "$1")" ] && tar -xf - -C "$1"`, "git", found.Path}, TimeoutSeconds: int32(sandboxGitTime.Seconds()),
	})
	if err != nil {
		return item, err
	}
	defer stream.Close()
	read, write := io.Pipe()
	go func() { _ = write.CloseWithError(gitrepo.Pack(dir, write)) }()
	go func() {
		defer read.Close()
		buffer := make([]byte, 64<<10)
		for {
			n, err := read.Read(buffer)
			if n > 0 && stream.Send(ctx, buffer[:n]) != nil {
				return
			}
			if err != nil {
				_ = stream.End()
				return
			}
		}
	}()
	_, stderr, err := sandboxOutput(ctx, stream, 1000)
	if err != nil {
		return item, err
	}
	outcome, err := stream.Outcome(ctx)
	if err != nil {
		return item, err
	}
	if outcome.Code != 0 {
		return item, db.SandboxProblemf(db.SandboxStart, "the code could not be saved in %s: there is something, or no room. %s", found.Path, sandboxText(stderr))
	}
	return db.SetSandboxGit(ctx, service.pool, item.OrganizationID, item.ID, found.SandboxGit)
}

// gitReason is for a person. Git never has the key in what it says: it is in a header.
func gitReason(err error) string {
	text := err.Error()
	return sandboxText([]byte(text[:min(len(text), 600)]))
}

// knownGit is the one of a sandbox, with its account if it is still there.
func (service SandboxService) knownGit(ctx context.Context, item db.Sandbox) (gitSource, error) {
	if item.Git == nil {
		return gitSource{}, db.SandboxProblemf(db.SandboxUnsupported, "the sandbox %s did not start with a repository", item.Name)
	}
	found := gitSource{SandboxGit: *item.Git}
	if found.ConnectionID == "" {
		return found, nil
	}
	connection, err := db.GetGitConnection(ctx, service.pool, item.OrganizationID, found.ConnectionID)
	if err != nil {
		return found, db.SandboxProblemf(db.SandboxNotFound, "the account of %s is not connected any more: connect it again in Repositories", found.Name)
	}
	server, err := connection.Server()
	if err == nil {
		found.repository, err = server.Repository(ctx, found.RepositoryID)
	}
	if err != nil {
		return found, db.SandboxProblemf(db.SandboxNotFound, "the repository %s does not answer: %s", found.Name, err)
	}
	found.connection, found.URL = &connection, found.repository.HTTPS
	return found, nil
}

// patchOf is what changed in the folder of the code since it came. With git in the sandbox, it says it. Without it, the
// panel gets the files and compares them.
func (service SandboxService) patchOf(ctx context.Context, item db.Sandbox, found gitSource) ([]byte, error) {
	const script = `cd "$1" 2>/dev/null || exit 95
command -v git >/dev/null 2>&1 || exit 96
g() { git -c safe.directory='*' -c core.fsmonitor=false -c core.hooksPath=/dev/null -c core.autocrlf=false "$@"; }
d=$(mktemp -d) || exit 1; trap 'rm -rf "$d"' EXIT; export GIT_INDEX_FILE="$d/index"
g read-tree "$2" && g add --all && g diff --cached --binary --full-index --no-ext-diff --no-textconv --no-color --no-renames "$2"`
	run := func(most int, command ...string) ([]byte, sandboxOutcome, error) {
		stream, err := openSandbox(ctx, service.pool, item, sandboxOperation{Op: "exec", Command: command, TimeoutSeconds: 120})
		if err != nil {
			return nil, sandboxOutcome{}, err
		}
		defer stream.Close()
		_ = stream.End()
		out, _, err := sandboxOutput(ctx, stream, most)
		if err != nil {
			return nil, sandboxOutcome{}, err
		}
		outcome, err := stream.Outcome(ctx)
		return out, outcome, err
	}
	patch, outcome, err := run(gitrepo.MostPatch+1, "/bin/sh", "-c", script, "git", found.Path, found.Commit)
	switch {
	case err != nil:
		return nil, err
	case outcome.Code == 95:
		return nil, db.SandboxProblemf(db.SandboxNotFound, "the folder %s is not in the sandbox any more", found.Path)
	case len(patch) > gitrepo.MostPatch:
		return nil, db.SandboxProblemf(db.SandboxInvalid, "%s: is there something that should be in .gitignore?", gitrepo.ErrTooLarge)
	case outcome.Code == 0:
		return patch, nil
	}
	files, outcome, err := run(gitrepo.MostFolder+1, "/bin/sh", "-c", `cd "$1" && tar -cf - --exclude ./.git .`, "git", found.Path)
	if err != nil {
		return nil, err
	}
	if outcome.Code != 0 || len(files) > gitrepo.MostFolder {
		return nil, db.SandboxProblemf(db.SandboxInvalid, "the folder %s has more than %d MB, and the sandbox has no git to say what changed: install it there", found.Path, gitrepo.MostFolder>>20)
	}
	dir, remove, err := gitFolder()
	if err != nil {
		return nil, err
	}
	defer remove()
	err = found.withGit(ctx, readCode, func(remote gitrepo.Remote, _ *gitprovider.Server) (err error) {
		patch, err = gitrepo.PatchOfFolder(ctx, remote, found.Commit, dir, bytes.NewReader(files))
		return err
	})
	if err != nil {
		return nil, db.SandboxProblemf(db.SandboxStart, "Norix could not compare the code: %s", gitReason(err))
	}
	return patch, nil
}

func (service SandboxService) changedCode(ctx context.Context, item db.Sandbox) (found gitSource, patch []byte, changes []gitrepo.Change, err error) {
	if found, err = service.knownGit(ctx, item); err != nil {
		return found, nil, nil, err
	}
	if patch, err = service.patchOf(ctx, item, found); err != nil {
		return found, nil, nil, err
	}
	if changes, err = gitrepo.Changes(ctx, patch); err != nil {
		err = db.SandboxProblemf(db.SandboxStart, "%s", gitReason(err))
	}
	return found, patch, changes, err
}

func (service SandboxService) GetSandboxDiff(ctx context.Context, request *paasv1.GetSandboxDiffRequest) (*paasv1.GetSandboxDiffResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxGitTime)
	defer cancel()
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("read the changes", err)
	}
	found, patch, changes, err := service.changedCode(ctx, item)
	if err != nil {
		return nil, sandboxError("read the changes", err)
	}
	out := &paasv1.GetSandboxDiffResponse{Patch: patch, BaseCommit: found.Commit}
	for _, one := range changes {
		out.Files = append(out.Files, &paasv1.SandboxFileChange{Path: one.Path, State: one.State, Additions: int32(one.Additions), Deletions: int32(one.Removed), StartsWork: gitrepo.StartsWork(one.Path)})
	}
	return out, nil
}

type pullRequest struct {
	title, description, branch, into string
	allowWork                        bool
}

// propose makes a branch with the changes of a sandbox, and opens its pull request.
func (service SandboxService) propose(ctx context.Context, item db.Sandbox, asked pullRequest) (made pullRequest, number int64, page string, err error) {
	ctx, cancel := context.WithTimeout(ctx, sandboxGitTime)
	defer cancel()
	made = asked
	if made.title = strings.TrimSpace(made.title); made.title == "" || len(made.title) > 250 || strings.ContainsAny(made.title, "\r\n\x00") || len(made.description) > 60000 {
		return made, 0, "", db.SandboxProblemf(db.SandboxInvalid, "the title is missing, or it has more than one line or 250 letters")
	}
	found, patch, changes, err := service.changedCode(ctx, item)
	if err != nil {
		return made, 0, "", err
	}
	if found.connection == nil {
		return made, 0, "", db.SandboxProblemf(db.SandboxUnsupported, "connect the account of %s in Repositories, and create the sandbox again, to propose its changes. Now you can download them", found.Name)
	}
	if len(changes) == 0 {
		return made, 0, "", db.SandboxProblemf(db.SandboxInvalid, "the sandbox did not change its code")
	}
	var work []string
	for _, one := range changes {
		if gitrepo.StartsWork(one.Path) {
			work = append(work, one.Path)
		}
	}
	if len(work) > 0 && !made.allowWork {
		return made, 0, "", db.SandboxProblemf(db.SandboxPolicyRefuses, "these files start something in %s as soon as they are in a branch, with the secrets that it has: %s. Look at them, and allow it", found.connection.Provider, strings.Join(work[:min(len(work), 10)], ", "))
	}
	if made.branch == "" {
		made.branch = "norix/" + strings.Trim(notInBranch.ReplaceAllString(strings.ToLower(item.Name), "-"), "-.") + "-" + time.Now().UTC().Format("20060102-150405")
	}
	if made.into == "" {
		made.into = found.repository.DefaultBranch
		server, err := found.connection.Server()
		if err == nil {
			if branches, err := server.Branches(ctx, found.repository); err == nil {
				for _, name := range branches {
					if name == found.Ref {
						made.into = name
					}
				}
			}
		}
	}
	dir, remove, err := gitFolder()
	if err != nil {
		return made, 0, "", err
	}
	defer remove()
	message := made.title
	if made.description != "" {
		message += "\n\n" + made.description
	}
	started, sent := false, false
	err = found.withGit(ctx, map[string]string{"contents": "write", "pull_requests": "write"}, func(remote gitrepo.Remote, server *gitprovider.Server) error {
		started = true
		if err := gitrepo.Publish(ctx, remote, gitrepo.Proposal{Base: found.Commit, Branch: made.branch, Message: message, Patch: patch}, dir); err != nil {
			return err
		}
		sent = true
		number, page, err = server.OpenPullRequest(ctx, found.repository, made.branch, made.into, made.title, made.description)
		return err
	})
	var answer *gitprovider.Error
	if errors.As(err, &answer) && found.connection.Provider == gitprovider.GitHub && !started {
		return made, 0, "", db.SandboxProblemf(db.SandboxUnsupported, "the GitHub App of Norix can only read the code. To open pull requests, give it \"Contents: Read and write\" in %s/settings/apps/%s/permissions, and accept it in its installation", found.connection.Address, found.connection.App.Slug)
	}
	if err != nil && sent {
		return made, 0, "", db.SandboxProblemf(db.SandboxStart, "the branch %s is in the repository, and its pull request could not be opened: %s", made.branch, gitReason(err))
	}
	if err != nil {
		return made, 0, "", db.SandboxProblemf(db.SandboxStart, "the changes could not be proposed: %s", gitReason(err))
	}
	return made, number, page, nil
}

func (service SandboxService) OpenSandboxPullRequest(ctx context.Context, request *paasv1.OpenSandboxPullRequestRequest) (*paasv1.OpenSandboxPullRequestResponse, error) {
	identity, err := service.mutator(ctx)
	if err != nil {
		return nil, err
	}
	item, err := usableSandbox(ctx, service.pool, identity.OrganizationID, request.GetId())
	if err != nil {
		return nil, sandboxError("propose the changes", err)
	}
	made, number, page, err := service.propose(ctx, item, pullRequest{request.GetTitle(), request.GetDescription(), request.GetBranch(), request.GetInto(), request.GetAllowWork()})
	if err != nil {
		return nil, sandboxError("propose the changes", err)
	}
	service.audit(ctx, identity, "pull_request", item, map[string]string{"repository": item.Git.Name, "branch": made.branch, "url": page})
	return &paasv1.OpenSandboxPullRequestResponse{Url: page, Number: number, Branch: made.branch}, nil
}
