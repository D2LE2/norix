# ADR-012: Connected accounts of GitHub, GitLab and Gitea

## Status

**Accepted** (2026-12-29) · Issue [#327](https://github.com/D2LE2/norix/issues/327) · Related [ADR-003](./ADR-003-build-secrets.md), deploy keys ([#328](https://github.com/D2LE2/norix/issues/328))

## Context

Until now a person pastes the link of a repository. A private one needs a deploy key that they copy by hand, and deploying on each push needs a webhook with its secret, for each app. We want to connect an account once and choose from a list, without keeping more power than needed.

## Decision

**GitHub: an App for each panel.** The panel gives GitHub a manifest, and GitHub makes an App that only that account can install. Nobody has to share one App between all the installations of Norix. It asks for three permissions: read the code, read the metadata, and write in pull requests. It cannot change the code.

- The private key of the App stays in the control plane, encrypted. From it come tokens that last one hour.
- A node that builds asks for its own token at that moment. The token reads one repository, and only while that node makes that build. It goes to git in the environment, for that server only: not in the address, in an argument, in a file or in a log.

**GitLab and Gitea: an access key of the person, and a deploy key for each repository.** They have nothing like the App that works in any installation. The key of the account can do more than Norix needs, and the panel says so. That is why it never leaves the control plane: Norix uses it to add a deploy key that only reads, and the node gets that one. The panel also asks the SSH server who it is when an app starts to use the repository, and from then on the nodes only accept that identity.

**Changes arrive by webhook**, at `/hooks/git/<connection>`. The signature is checked over the bytes that arrived, before they are read: HMAC-SHA256 in GitHub and Gitea. GitLab sends a secret instead, which is compared in constant time.

**The way back from GitHub** carries a random state that the panel keeps as a hash. It works once, for one hour, and only for the person who started. The panel does not trust an installation id from the address: it asks GitHub which one is of its App.

**The address of a GitLab or a Gitea** goes through the same checks as a Git address, again at each connection, and without following redirects. A private one needs `NORIX_GIT_SSRF_ALLOWLIST`, which only the one who runs the server can change.

**Previews.** A pull request from a fork never has one: anyone can open it, and its code would run on the nodes. The others go to an isolated environment, *Previews*, without the variables of the app.

## Consequences

- The old webhook (`/hooks/github/<token>`), the previews of `NORIX_GITHUB_WEBHOOK_SECRET` and the deploy keys keep working.
- Webhooks need a public `https://` address in `NORIX_PUBLIC_URL`.
- One GitHub account has one App. Another account or organization needs its own.
- Disconnecting removes from the account what Norix added. The App itself stays in the list of the person until they delete it: GitHub does not let an App delete itself.
- With the first SSH connection, the panel trusts the server that answers. An attacker in the middle at that moment could take its place. The keys of github.com and gitlab.com are already in the agent and cannot be replaced.

## Not in this decision

Compose apps from a connected account, and checks or statuses in the pull requests: they need more permissions.
