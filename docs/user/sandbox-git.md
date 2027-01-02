# Code from a repository

**Español:** [es/sandbox-git.md](./es/sandbox-git.md)

A [sandbox](./sandboxes.md) can start with the code of a Git repository. When the work is done, you see what changed, and Norix opens a pull request with it. **The program proposes, and a person decides what goes in.**

It is **Beta**. Its page in the panel comes later; now it is in the CLI, the API, the SDKs and [the assistants](./mcp.md).

## Start

```bash
norix sandbox create --project PROJECT_ID --name fix --template node --git acme/web
norix sandbox exec --id fix --cwd /root/web -- sh -c 'npm ci && npm test'
# … an agent, or you, change the code …
norix sandbox git diff --id fix --stat
norix sandbox git diff --id fix
norix sandbox git propose --id fix --title "Fix the date of the invoices"
```

- `--git` is `owner/name` of an account of GitHub, GitLab or Gitea that is connected in [Repositories](./git-providers.md), or the address of a public repository.
- `--git-ref` is a branch, a tag or a commit. Without it, the main branch. `--git-path` is where the code goes: `/root/web` here.
- Only the last commit comes, without its history, its submodules or the files of Git LFS.

## Where the keys are

- **No key enters in the sandbox**, to read or to write. The panel downloads the code and puts the files there. For GitHub, it uses a key that is only for that repository, and ends it when it has the code.
- So `git push` does not work inside. The address of the repository is there, without a key.
- To open a pull request, the panel takes only the changes, applies them in a copy of its own, and sends one commit to a **new branch**. It never changes one that exists.

## The pull request

- It has all that changed since the start, also what the program committed, and without what `.gitignore` says.
- The branch is `norix/` and the name of the sandbox, or `--branch`. It goes to the branch that the sandbox started from, or `--into`.
- **Files that start something alone are refused**, such as `.github/workflows` or `.gitlab-ci.yml`: your server runs them as soon as the branch exists, maybe with your secrets. Look at them, and then use `--allow-work`. An assistant cannot.
- Look at the rest too before you let your CI run it. A change in `package.json`, a `Makefile` or a test also runs there.
- **With GitHub**, the App that Norix made can only read the code. To open pull requests, give it *Contents: Read and write* in its settings in GitHub, **Permissions & events**, and accept it in its installation. Even so, each key that Norix asks for is only for what it does at that moment.
- With GitLab and Gitea, the key of the account needs the permission to write in the repository and to open merge requests.

## Packages that are ready

To not download the same packages each time:

- **A [template](./sandboxes.md#templates)** that has them: `norix sandbox template build --project PROJECT_ID --name web --from node --run 'npm install -g pnpm typescript'`. Then `--template web --git acme/web`.
- **A [volume](./sandboxes.md#volumes)** for the cache of the packages: `--volume npm:/root/.npm`, or `/root/.cache/pip` for Python. One sandbox at a time has it.

## If something fails

- **"is not in an account of Repositories".** Connect the account, or choose the repository in the settings of the App in GitHub.
- **"could not be downloaded".** It says what Git said. The sandbox is not created.
- **"has more than 100 MB, and the sandbox has no git".** Without Git in the sandbox, the panel compares the files itself, and only up to there. Use a template with Git, for example with `--run 'apk add git'`.
- **"the changes have more than 10 MB".** Something is there that should be in `.gitignore`.
- **"the branch … is in the repository, and its pull request could not be opened".** Open it by hand in your server.

In the API: `git` in `CreateSandbox`, `GetSandboxDiff` and `OpenSandboxPullRequest`. In the SDKs: `git`, `diff` and `open_pull_request`.

It was tried with a simulated Gitea and the real Git, and not with an account of GitHub, GitLab or Gitea.
