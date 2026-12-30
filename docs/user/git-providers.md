# Repositories: GitHub, GitLab and Gitea

Connect your account once in **Repositories**, and choose the repositories from a list, also the private ones. Only the owner and administrators can connect one.

> **Not tried yet with real accounts of GitHub and GitLab.** The tests use a real Gitea, and simulated GitHub and GitLab (#327).

The panel needs a public address with HTTPS in `NORIX_PUBLIC_URL`, so that they can tell it about the changes.

## GitHub

1. **Repositories** → **Connect GitHub**. For an organization, write its name.
2. GitHub shows an App with a name like `Norix ABCD1234`. Create it. It is only for your panel and your account.
3. Choose the repositories, and you are back in the panel.

**Choose repositories** changes them later. To connect another account or organization, connect GitHub again.

The App reads the code, knows when there are changes and writes in the pull requests. It does not ask for permission to change the code.

With GitHub Enterprise Server, set `NORIX_GITHUB_URL` on the server of the panel.

## GitLab and Gitea

1. **Connect GitLab** or **Connect Gitea**, and write the address. Your own server also works.
2. Make a key there. The form has a link to the page.

| | Permissions of the key |
|---|---|
| GitLab | `api`. In each project, your account must be at least *Maintainer* |
| Gitea | `repository` and `issue` to read and write, `user` to read |

These permissions also let a program change the code. Norix does not do it, and the key never leaves the panel: for each private repository, Norix adds a deploy key that only reads, and the nodes use that one. A private repository needs the SSH of the server. When a key expires, connect the same account again with a new one: the apps stay.

A server inside a private network works only if the one who runs the panel allows it, on the panel and on the nodes:

```bash
NORIX_GIT_SSRF_ALLOWLIST=git.internal.example.com   # or 10.0.0.0/8
```

## A new app

**New resource** → **Git repository** shows your repositories and their branches. **Paste a link** has the form without an account. You choose what happens later, and you can change it in the **Settings** of the app:

- **When you push changes to that branch**: deploy alone, or nothing.
- **When you open a pull request**: nothing, or create a [preview](./previews.md). It has its own address, and Norix writes it in the pull request. It runs in the environment *Previews*, which does not share a network with the others, and it does not have the variables of the app. **A pull request from a fork never has a preview.** One app for each repository can make them.

If you write another link in the settings of the app, it stops following the repository of the account.

## Disconnect

The apps keep working, but they stop deploying alone. Norix cannot build the ones of private repositories until you connect the account and choose them again. Norix removes its webhooks and keys from the account. In GitHub, also delete the App in *Settings → Developer settings → GitHub Apps*.

## What is kept

The private key of the App, the keys and the secrets of the webhooks are encrypted with `NORIX_BUILD_SECRETS_KEY`. The API never returns them. Why it works like this: [ADR-012](../adr/ADR-012-git-providers.md).

## With the API

`GET` and `POST /api/git/connections`, `DELETE /api/git/connections/<id>`, `GET /api/git/connections/<id>/repositories`, and `GET` and `PUT /api/apps/<id>/git`. An app must exist before you link it.
