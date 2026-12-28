# Deploying

## Prerequisites

- At least one **connected** node with `dockerSocket` (or containerd) **true**
- App created under a project

If no connected node has Docker or containerd, deploys fail with `no online node with Docker or containerd`. Fix: install Docker on a worker and ensure the agent reports it (see [Nodes](./nodes-agents.md) and runbook note in [`BARE_INSTALL.md`](../runbooks/BARE_INSTALL.md)).

## Deploy from image

1. Open the app
2. Set image (example: `nginx:alpine`)
3. **Deploy**
4. Wait until status is running; check logs if needed

## Stop and restart

On the app page:

- **Stop** keeps the app and the stopped container on the node. **Start** starts that same container if the image, variables, ports and mounts did not change; otherwise it creates a new one.
- **Restart** and **Deploy** queue another deploy (generation + 1). The agent replaces the container.
- Restarting the agent or the panel does not touch running containers ([runbook](../runbooks/AGENT_CP_RESTART_ADOPT.md)).
- A stopped app stays stopped, and keeps its domain, even if its node goes down.
- **Pause** is not implemented. Stop is the way to halt a container without deleting the row.

## Delete

**Delete** has two phases. The app stays in the list until its container is really gone:

| Status | Meaning |
|---|---|
| `deleting` | The node is removing the container and the proxy is removing the route. Deploy, edit and going back to another version are rejected. |
| (not listed) | The node confirmed. The delete is complete. |
| `orphaned` | The node has had no connection for more than 5 minutes and nobody can confirm. If it comes back, the delete finishes by itself. |

An `orphaned` app offers **Delete anyway**. The container may still exist on that node: see the [runbook](../runbooks/STUCK_DELETING.md).

[Named volumes](./volumes.md) are kept. A project can be deleted only when it has no apps, stacks or databases.

## Deploy from Git

1. Provide Git URL, and a branch, a tag or a commit. If it does not exist, the build fails and says so. Without one, Norix uses `main`, or the default branch of the repository
2. Dockerfile path if not default
3. **Deploy from Git** — a build runs on a capable node, then the resulting image is scheduled

The build uses only files of the repository. Norix refuses with `path outside repository`:

- a Dockerfile or Compose path that is absolute, contains `..`, or is a symbolic link to another place;
- a Compose service whose build folder or build secret is outside the repository.

The address must use HTTPS or SSH. The temporary copy is removed when the build ends, also when it fails.

### Railpack (no Dockerfile)

If the repo has **no** Dockerfile / Containerfile / compose file, Norix falls back to **[Railpack](https://railpack.com/)** when it finds:

| Marker | Detected as |
|---|---|
| `package.json` | Node.js |
| `go.mod` | Go |
| `pyproject.toml` / `requirements.txt` / `Pipfile` | Python |
| `index.html` | Static site |

The agent installed with Docker already has it. Other builder nodes need `railpack` on `PATH` and a BuildKit daemon (`BUILDKIT_HOST`, or Norix starts a `norix-buildkit` container). Install:

```bash
curl -sSL https://railpack.com/install.sh | sh
```

Examples without Dockerfiles: [`examples/`](../../examples/). The log of the build is in the app → **Deployments**, the same as for a Dockerfile.

Build nodes need Docker. Progress and logs appear under builds / app logs in the UI.

### Build concurrency and limits (#24)

Builds run in parallel on each node, up to `NORIX_BUILD_CONCURRENCY` (default `2`, clamped to 1–8) on the agent and on the embedded runtime. A build over the limit waits and shows `queued` in the **Build** tab, with a log line such as `queued: 2 of 2 build slots busy`.

| Variable | Default | Effect |
|---|---|---|
| `NORIX_BUILD_CONCURRENCY` | `2` | Builds that run at once on one node |
| `NORIX_BUILD_TIMEOUT_SECS` | `3600` | Wall-clock limit per build (60–21600). On timeout the build fails and its git/docker children are killed |
| `NORIX_BUILDKIT_CPUS` / `NORIX_BUILDKIT_MEMORY` | unset | CPU and memory limits (for example `2` and `4g`) for the shared BuildKit container used by Railpack. They apply when Norix starts that container |

`docker build` runs in the Docker daemon and is not limited by these variables. Use Docker's own limits for that path.

### Git URL SSRF controls

Norix validates Git remotes before clone (panel and agent):

- Allowed schemes by default: `https://`, `ssh://`, and scp-like `git@host:path`
- `http://`, `file://`, and `git://` are rejected
- After DNS lookup, loopback, RFC1918, link-local, CGNAT (`100.64.0.0/10`), and IPv6 ULA are rejected (including cloud metadata `169.254.169.254`)

For private Git hosts (lab / self-hosted), set a comma-separated allowlist on the panel **and** agent:

```bash
# hostnames and/or CIDRs that may resolve to otherwise-blocked addresses
export NORIX_GIT_SSRF_ALLOWLIST=git.internal.example,10.10.0.0/16
```

Allowlisting a hostname still does **not** reopen blocked schemes (`http://`, etc.).

## GitHub push webhook

Norix can build and deploy an app after each push to its branch.

1. In the panel, open the app → **Settings** → **Deploy on push** → **Create webhook**. You need the owner or admin role.
2. Copy the **Payload URL** and the **Secret**. Norix does not show the secret again.
3. In GitHub → repo → **Settings → Webhooks → Add webhook**, paste both. Content type: `application/json`. Event: just the `push` event.

- Only a push to the branch of the app starts a build. Pushes to other branches, tags and other events get **202** and do nothing.
- Requests without a valid signature (`X-Hub-Signature-256`) get **401**.
- To change the secret, create a new webhook, update GitHub, and revoke the old one.
- `NORIX_BUILD_SECRETS_KEY` encrypts the secrets. If it changes, create the webhooks again.

**Webhooks from versions before 1.0.0-rc.1 do not work since 1.0.0.** They used the token of their address as their secret, so anyone who saw the address (for example, in the log of a proxy) could start builds. A push gets the answer `410` with this explanation, and the app marks them as **Does not work**. Create a new one, change its address and its secret in GitHub, and revoke the old one.

| API (session Bearer, owner or admin) | |
|---|---|
| `GET /api/webhooks/workloads/{workloadID}` | List, with the last use. Never shows secrets |
| `POST /api/webhooks/workloads/{workloadID}` | Create. Returns `webhook_url` and `secret` |
| `DELETE /api/webhooks/workloads/{workloadID}/{id}` | Revoke |

## Compose stacks

A `docker-compose.yml` from Git runs as one unit with `docker compose up` on an agent: volumes, commands, healthchecks and one-shot jobs included. See [Compose stacks](./compose-stacks.md).

## After deploy

- Hit the service via node IP + published port, or
- Attach a [domain](./domains.md) for HTTPS
