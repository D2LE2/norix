# Preview environments

PR previews deploy a unique URL for each pull request (#21).

> **Beta.** Several repositories can use the same panel. All their previews go to the same project.

## How it works

1. Open **Previews** in the panel. It gives you the three lines to add to the panel, and the address for GitHub.
2. Add a GitHub webhook for `pull_request` events to `POST /api/webhooks/github`.
3. On open / sync / reopen, Norix creates (or updates) a git app named `pr-<number>-<repository>-<code>`, queues a build from the PR head SHA, sets domain `pr-<n>.<repository>-<code>.preview.localhost`, and comments the URL on the PR when `NORIX_GITHUB_TOKEN` is set.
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
| `NORIX_PREVIEW_TTL_SECONDS` | no | Default `86400` (1 day), max 7 days |
| `NORIX_PREVIEW_DOCKERFILE` | no | Default `Dockerfile` |
| `NORIX_PREVIEW_CONTAINER_PORT` | no | Default `80` |

Wildcard DNS for `*.preview.<your-domain>` and Caddy edge routing are needed for public HTTPS hosts; local labs use `*.preview.localhost` via the edge port (`NORIX_EDGE_HTTPS_PORT`).

## GitHub webhook

Payload URL: `https://YOUR_CP/api/webhooks/github`  
Content type: `application/json`  
Secret: same as `NORIX_GITHUB_WEBHOOK_SECRET`  
Events: **Pull requests**

**Previews** lists the ones that exist, with a link to the pull request, to the app and to its address. The ones whose time ends are deleted by themselves; Norix looks every 30 seconds.
