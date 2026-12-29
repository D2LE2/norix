# Preview environments

PR previews deploy a unique URL for each pull request (#21).

> **Beta.** Several repositories can use the same panel. All their previews go to the same project.

With a [connected account](./git-providers.md) of GitHub, GitLab or Gitea you do not need any of this: choose **Create a preview** in the app. This page is for the webhook without an account.

## How it works

1. Open **Previews** in the panel. It gives you the three lines to add to the panel, and the address for GitHub.
2. Add a GitHub webhook for `pull_request` events to `POST /api/webhooks/github`.
3. On open / sync / reopen, Norix creates (or updates) a git app named `pr-<number>-<repository>-<code>`, queues a build from the PR head SHA, adds the domain `pr-<n>.<repository>-<code>.<NORIX_PREVIEW_DOMAIN>`, and writes the URL in one comment of the PR when `NORIX_GITHUB_TOKEN` is set. The address opens when the build ends.
4. On close, on TTL expiry, or when you choose **Delete** in the panel, the preview is marked destroyed and its app is deleted.

## Panel env

With Docker they go in `/data/norix/source/.env`; without Docker, in `/etc/norix/control-plane.env`. Restart the panel after you change them.

| Variable | Required | Meaning |
|---|---|---|
| `NORIX_GITHUB_WEBHOOK_SECRET` | yes | HMAC secret for `X-Hub-Signature-256` |
| `NORIX_PREVIEW_ORG_ID` | yes | Organization UUID that owns preview apps |
| `NORIX_PREVIEW_PROJECT_ID` | yes | Project UUID where `pr-*` apps live |
| `NORIX_GITHUB_TOKEN` | for comments | PAT / app token with `issues:write` |
| `NORIX_GITHUB_API` | no | Default `https://api.github.com` |
| `NORIX_PREVIEW_DOMAIN` | for other people to open them | The end of every address, such as `preview.example.com`. Default `preview.localhost`, which opens only on the server itself |
| `NORIX_PREVIEW_TTL_SECONDS` | no | Default `86400` (1 day), max 7 days |
| `NORIX_PREVIEW_DOCKERFILE` | no | Default `Dockerfile` |
| `NORIX_PREVIEW_CONTAINER_PORT` | no | Default `80` |

For addresses that open from the internet, set `NORIX_PREVIEW_DOMAIN` and create the DNS record `*.preview.example.com`, which points to the server with the proxy. Each preview asks for its own certificate.

## What does not get a preview

- **A pull request from another repository (a fork).** Anyone can open one, and its code would run on your server, in the project of the previews. Norix answers **202** with `skipped`. To see it, someone of the project pushes that branch to the repository.
- **A preview that does not fit in the [limits of the team](./access.md#teams).** Norix answers **422** with the limit, and GitHub shows the delivery as failed. Each preview counts as an app with 1 processor and 512 MB.

Use a project only for previews: they share its network and its variables, so they must not reach the databases of your real apps.

## GitHub webhook

Payload URL: `https://YOUR_CP/api/webhooks/github`  
Content type: `application/json`  
Secret: same as `NORIX_GITHUB_WEBHOOK_SECRET`  
Events: **Pull requests**

**Previews** lists the ones that exist, with a link to the pull request, to the app and to its address. The ones whose time ends are deleted by themselves; Norix looks every 30 seconds.
