<h1 align="center">Norix</h1>

<p align="center">
  Open-source, self-hostable PaaS control plane.<br>
  Point it at a Git repo or container image — it builds, schedules, routes, and TLS-terminates your app.<br>
  Manage it from the web dashboard; agents and the edge proxy run on your own servers.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue" alt="License" /></a>
  <a href="https://github.com/D2LE2/norix"><img src="https://img.shields.io/badge/github-D2LE2%2Fnorix-0b7285" alt="GitHub" /></a>
  <a href="docs/ESTADO_Y_PLAN_V1.md"><img src="https://img.shields.io/badge/status-beta-0b7285" alt="Status" /></a>
  <a href="VERSION"><img src="https://img.shields.io/badge/version-1.0.0-0b7285" alt="Version" /></a>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="docs/user/README.md">User guide</a> ·
  <a href="#how-it-works">How It Works</a> ·
  <a href="#interfaces">Interfaces</a> ·
  <a href="#features">Features</a> ·
  <a href="CONTRIBUTING.md">Contributing</a> ·
  <a href="#contributors">Contributors</a> ·
  <a href="README.es.md">Español</a>
</p>

<p align="center">
  <img src="docs/images/dashboard-preview.svg" alt="Norix dashboard preview" width="720" />
</p>

---

## Install

Norix runs on a Linux VPS you control. **One command** installs the control plane. Pick a mode:

| Mode | Command | Needs Docker? |
|---|---|---|
| **Docker** (default) | `… \| bash` | Yes — installs Engine if missing; panel + Postgres in Compose; this host can run workloads via `docker.sock` |
| **Bare** | `… \| bash -s -- --mode bare` | No — system Postgres + release binary (SHA256 and signature checked) + systemd. Add Docker/agent later for container workloads |

Until `get.norix.dev` exists, the installer is served from this GitHub repo.

### Verify release binaries (download → verify → run)

Prefer pinning a release tag. The bare installer and `install-agent.sh` check **SHA256SUMS** and the **cosign** signature, and stop if either fails or cannot be downloaded. If the server has no `cosign`, they download a fixed version (about 100–150 MB), check its hash and remove it at the end. Manual flow:

```bash
TAG=v1.0.0
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
ASSET=norix-control-plane-linux-${ARCH}

curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/${ASSET}"
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/SHA256SUMS"
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/${ASSET}.cosign.bundle"

sha256sum -c SHA256SUMS --ignore-missing   # must succeed

# Needs cosign: https://docs.sigstore.dev/cosign/system_config/installation/
cosign verify-blob \
  --bundle "${ASSET}.cosign.bundle" \
  --certificate-identity-regexp '^https://github[.]com/D2LE2/norix/[.]github/workflows/release[.]yml@.*' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  "${ASSET}"

sudo install -m 755 "${ASSET}" /usr/local/bin/norix-control-plane
```

Only for your own builds: `NORIX_SKIP_CHECKSUM=1` (with local `NORIX_BINARY_FILE`) or `NORIX_SKIP_COSIGN=1` / `install-agent.sh --skip-cosign`. Do not use these in production.

### Docker mode

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0 bash
```

### Bare mode (no Docker)

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0 bash -s -- --mode bare
```

Labs / containers without systemd:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0 bash -s -- --mode bare --supervise none
```

Optional: `--port 8000`, `--public-url https://norix.example.com`, and `--panel-domain norix.example.com --acme-email you@example.com` to put the panel behind Caddy with automatic HTTPS ([production TLS](docs/user/production-tls.md)). Re-runs are idempotent and keep the existing configuration.

Full bare walkthrough (TLS, upgrades, manual fallback): [`docs/runbooks/BARE_INSTALL.md`](docs/runbooks/BARE_INSTALL.md).

Both modes print a URL like `http://YOUR_IP:8000`. Create the **first admin** with the **installation token** that the installer prints, over HTTPS or through an SSH tunnel ([Getting started](docs/user/getting-started.md)).

```bash
curl -sf http://127.0.0.1:8000/healthz
```

Pin any branch or tag with `NORIX_REF=`. To track unreleased changes, use `NORIX_REF=main`.

> The commands install the last release. The documentation on `main` can describe changes that are not published yet: they are under **Unreleased** in [`CHANGELOG.md`](CHANGELOG.md).

### Add worker nodes

Create a join token under **Nodes**, then on each worker:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/install-agent.sh \
  | bash -s -- --control-plane https://norix.example.com --token '…'
# auto: systemd on a real VPS; nohup in labs/containers without systemd
# (--supervise none|systemd, --no-start, --foreground also supported)
```

Workers need **Docker or containerd** for Git builds and containers (bare control plane alone is not enough).

<details>
<summary>Docker Compose without the curl installer</summary>

```bash
git clone https://github.com/D2LE2/norix.git && cd norix
git checkout v1.0.0
cp deploy/norix/env.production.example .env   # set strong passwords
docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml up -d --build
```

Panel: `http://SERVER_IP:8000`. The **agent** mounts `/var/run/docker.sock` (not the control plane) — treat that host as trusted. See [docker-socket.md](docs/user/docker-socket.md). Back up `.env` off-box.

</details>

Local development (Postgres + `go run` + Vite) lives in [`CONTRIBUTING.md`](CONTRIBUTING.md#local-development-full-path).

---

## How It Works

Point Norix at a source — a **container image** or a **Git repo** — and it runs one loop end to end:

1. **Declare.** Create a project/workload in the dashboard (image, port, replicas, schedule strategy, optional git URL).
2. **Build (git).** An online node clones the repo, auto-detects a `Dockerfile` / `Containerfile` or `compose.yaml`, builds an image, and optionally pushes to a registry.
3. **Schedule.** The control plane places replicas across online, non-cordoned workers (spread / binpack, zones, KVM filter).
4. **Reconcile.** Agents (or the embedded local runtime) apply desired `run` / `stop` until observed state matches.
5. **Route + TLS.** Domains map through the Caddy proxy that the installer starts, with a Let's Encrypt certificate for public names.
6. **Operate.** Heartbeats, metrics, backups, and alerts under Ops. Cordon/drain evacuates workloads before reschedule.

Deleting a workload marks it **deleting**, stops the container on the owning node, then purges the row — so Docker containers are not left behind.

---

## Interfaces

- **Web dashboard** — projects, workloads, nodes (cordon/drain/zones), domains, ops.
- **Connect RPC / protobuf API** — `proto/v1` shared by Go, TypeScript, the Rust agent, and the Rust CLI.
- **Rust CLI (`norix`)** — deploy, logs, nodes, rollback against the same API ([user guide](docs/user/cli.md), [ADR-005](docs/adr/ADR-005-rust-cli.md)).
- **AI assistants (MCP)** — the panel serves MCP at `/mcp`; `norix-mcp` is the option for local programs ([user guide](docs/user/mcp.md), [#603](https://github.com/D2LE2/norix/issues/603)).
- **Rust agent** — enroll, heartbeat, build, reconcile, edge/mesh apply.
- **Terraform provider** — projects, apps, databases, domains and nodes as code ([user guide](docs/user/terraform.md), [`terraform-provider-norix/`](terraform-provider-norix/)).
- **Embedded local runtime** — opt-in (`NORIX_EMBEDDED_RUNTIME=1` + socket mount); default Docker mode uses the **agent** for reconcile ([#10](https://github.com/D2LE2/norix/issues/10)).

---

## Database & Row-Level Security (RLS)

Every tenant-scoped table has Postgres row-level security (RLS) enabled and forced, and queries run with the tenant set per transaction. The control plane takes two connection strings:

- **`MIGRATION_DATABASE_URL` (owner role)** — applies schema migrations at startup, takes backups, and must own the database (usually the `POSTGRES_USER` of the Compose stack). If it is unset, migrations run with `DATABASE_URL`, which only works when that role owns the schema (local development).
- **`DATABASE_URL` (application role, `norix_app`)** — a restricted role that RLS policies apply to.

> **Warning:** never point `DATABASE_URL` at the owner role.

> Requests run as `norix_app`. Work that starts before the tenant is known (sign-in, finding a session or a node by its token) and background loops run as `norix_system`, a role that the control plane creates and that sees every tenant only while no tenant is set. Neither role is a superuser or can bypass RLS. Details: [`docs/runbooks/MIGRATION_PERMISSIONS.md`](docs/runbooks/MIGRATION_PERMISSIONS.md).

---

## Features

| | |
|---|---|
| **Git → image → deploy** | Dockerfile / Containerfile auto-detect, Compose build fallback, build logs in UI |
| **Image deploys** | Public images (e.g. `nginx:alpine`) with host port allocation |
| **Multi-replica scheduler** | Spread / binpack, zones, affinity hooks, require-KVM for micro-VMs |
| **Cordon / drain** | Block scheduling; ordered evacuate + reschedule orphans |
| **Domains & TLS** | Caddy edge + ACME path for HTTPS hostnames |
| **Ops** | Postgres backups, node metrics, per-project notifications (webhook/Slack/Discord/email) for `deploy.*` / `node.down` / `backup.failed` |
| **Tenancy** | Postgres RLS, sessions, RBAC (owner/admin/member) |
| **Identity** | OIDC + TOTP (optional) |
| **Databases** | PostgreSQL, MySQL, MariaDB and Redis with checked, automatic backups. A PostgreSQL one can have a [live replica](docs/user/databases.md#a-live-replica-on-another-server) on another server (beta) |
| **Services** | [25 ready-made apps](docs/user/app-templates.md), such as WordPress or Nextcloud, with the database that they need |
| **Sandboxes** (beta) | A temporary place for code that an AI agent writes, [in a micro-VM or with gVisor](docs/user/sandboxes.md), with copies, templates and rules |
| **Integrations** (beta) | [Logs](docs/user/log-drains.md) and [audit log](docs/user/audit-export.md) outside of Norix, [secrets from Vault or AWS](docs/user/external-secrets.md), and [clouds without a saved key](docs/user/workload-identity.md) |
| **SDKs** | Minimal, experimental TypeScript, Python and Go clients in [`sdk/`](sdk/) |

---

## Deploy Anywhere

- Any Linux VPS or bare metal (amd64 / arm64)
- Multi-server: one control plane, agents on each worker ([3-node runbook](docs/runbooks/BETA1_3NODE_INSTALL.md))

---

## Status

**1.0.0**: from this version, a change that breaks the API needs a 2.0. The [table of what is ready](VISION.md#3-honest-status-feature-maturity) says which parts are stable and which are beta or experimental. Nobody outside the project has reviewed its security yet. Living status: [`docs/ESTADO_Y_PLAN_V1.md`](docs/ESTADO_Y_PLAN_V1.md) · vision: [`VISION.md`](VISION.md) · backlog: [`ISSUES.md`](ISSUES.md).

**Spanish:** [`README.es.md`](README.es.md) · [`CONTRIBUTING.es.md`](CONTRIBUTING.es.md).

---

## Repository layout

| Path | Role |
|---|---|
| `control-plane/` | Go Connect server, migrations, scheduler, local runtime |
| `web/` | React + Vite dashboard (embedded in prod builds) |
| `agent/` | Rust node agent |
| `cli/` | Rust CLI (`norix`) — [ADR-005](docs/adr/ADR-005-rust-cli.md) |
| `terraform-provider-norix/` | Terraform provider (Go) |
| `sdk/` | Minimal experimental SDKs (Go, Python, TypeScript) |
| `mcp/` | Rust MCP server (`norix-mcp`) for AI clients — [docs/user/mcp.md](docs/user/mcp.md) |
| `deploy/norix/` | Compose prod/dev stacks |
| `scripts/get-norix.sh` | Installer (`--mode docker\|bare`) |
| `scripts/install-agent.sh` | Worker join (systemd or nohup) |
| `docs/` | Plans and runbooks — start at [`docs/README.md`](docs/README.md) |
| `VISION.md` / `ISSUES.md` | Product vision and maturity matrix / how to find work in GitHub Issues |
| `README.es.md` / `CONTRIBUTING.es.md` | Spanish collaborator docs |

---

## Contributing

**Gitflow:** pick an issue → branch from **`main`** → PR to **`main`** (`develop` is retired).

See **[`CONTRIBUTING.md`](CONTRIBUTING.md)** (EN) or **[`CONTRIBUTING.es.md`](CONTRIBUTING.es.md)** (ES). Local stack: Postgres + control-plane `:8080` + Vite `:5173` (+ optional agent). Doc map: [`docs/README.md`](docs/README.md). Pick work from [GitHub Issues](https://github.com/D2LE2/norix/issues) (see [`ISSUES.md`](ISSUES.md) for milestones and labels).

---

## Contributors

Thanks to everyone shipping PRs and reviews:

<a href="https://github.com/D2LE2/norix/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=D2LE2/norix" alt="Norix contributors" />
</a>

| GitHub | Role |
|---|---|
| [@xiron902224](https://github.com/xiron902224) | Maintainer |
| [@Golden007-prog](https://github.com/Golden007-prog) | Collaborator |

To appear here: merge a PR to `main` (contributors graph) and/or accept a **Settings → Collaborators** invite (write access). Details: [`CONTRIBUTING.md`](CONTRIBUTING.md#collaborators--contributors-github).

---

## Security

Report vulnerabilities **privately** to the maintainers — not in public issues. Policy: [`SECURITY.md`](SECURITY.md).

Docker mode mounts the host Docker socket on the **agent** — treat that VPS as trusted ([docker-socket.md](docs/user/docker-socket.md)).

---

## License

Licensed under the [Apache License 2.0](LICENSE). Third-party components retain their own licenses.
