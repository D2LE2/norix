# Contributing to Norix

Thanks for helping. Norix is Apache-2.0 open source. Small, reviewable changes are preferred.

**Español:** [`CONTRIBUTING.es.md`](CONTRIBUTING.es.md) · [`README.es.md`](README.es.md)  
**Doc map:** [`docs/README.md`](docs/README.md)

Production install (VPS): [README Install](README.md#install). This file is for **developers** working in the monorepo.

**What to work on:** [`ISSUES.md`](ISSUES.md) or [GitHub Issues](https://github.com/D2LE2/norix/issues) — prefer **P0** / **good first issue**.

## Prerequisites (local)

| Tool | Notes |
|---|---|
| Git | Clone from GitHub |
| Docker | Postgres (and optional full stack) |
| Go | Match CI (see `.github/workflows/ci.yml` / `go.mod`) |
| [Bun](https://bun.sh) 1.4.5 | Dashboard. The version is in `web/package.json` |
| Node.js 22 | Only for the browser tests: the support of Bun in Playwright is new |
| Rust 1.88 | Agent + CLI (`agent/`, `cli/`; `rustup toolchain install 1.88.0`). CLI is Rust — [ADR-005](docs/adr/ADR-005-rust-cli.md) |
| `buf` (optional) | Proto lint/generate — required if you touch `proto/` |
| `curl` | Smoke checks |

## Gitflow (main only)

| Branch | Role |
|---|---|
| `main` | Default · **only** PR target |
| `feature/*`, `fix/*`, `docs/*`, `chore/*` | Short-lived, branched **from `main`** |
| `v*` tags | Releases |

```text
issue → branch from main → PR → main → (optional) tag v*
```

1. Comment on the issue that you are taking it.
2. `git fetch origin && git checkout main && git pull`
3. `git checkout -b docs/123-slug` (or `fix/` / `feat/` / `chore/`)
4. Implement + test locally.
5. Open a PR **to `main`**, fill [`.github/PULL_REQUEST_TEMPLATE.md`](.github/PULL_REQUEST_TEMPLATE.md), link `Fixes #N`.

## Local development (full path)

### 1. Clone and lab containers

```bash
git clone https://github.com/D2LE2/norix.git && cd norix
git checkout main

./scripts/dev-up.sh
# copies .env files if missing, starts postgres + pebble + caddy + registry,
# applies migrations, prints next steps
# tear down: ./scripts/dev-down.sh   # add --volumes to wipe data
```

Flags: `--minimal` (postgres only), `--no-registry`, `--no-migrate`.

Preflight: **Docker is required** (fails). Optional host tools (`wasmtime`, `/dev/kvm`, `cloud-hypervisor`/`firecracker`, `wg`/`wg-quick`) are **warnings only**.

Manual equivalent (postgres only):

```bash
cp .env.example .env
cp control-plane/.env.example control-plane/.env
cp web/.env.example web/.env
docker compose --env-file .env -f deploy/norix/docker-compose.yml up -d postgres
```

The control plane refuses to start without an encryption key for secrets. `dev-up.sh` writes one for you; on the manual path, set it yourself:

```bash
sed -i "s/^NORIX_BUILD_SECRETS_KEY=.*/NORIX_BUILD_SECRETS_KEY=$(openssl rand -hex 32)/" control-plane/.env
# local-only alternative (stores TOTP/WireGuard secrets in plaintext): NORIX_ALLOW_INSECURE_DEV_SECRETS=1
```

### 2. Control plane (host — not started by `dev-up`)

```bash
cd control-plane && set -a && . ./.env && set +a && go run ./cmd/server
# → http://127.0.0.1:8080/healthz  and  /status
```

### 3. Dashboard (second terminal)

```bash
cd web && bun install && bun run dev --host 127.0.0.1 --port 5173
# → http://127.0.0.1:5173  (API via Vite proxy / CORS)
```

Open the UI → create the **first admin** → create a project.

### 4. Agent on the same machine (optional, for real deploys)

Needs Docker socket on the host.

```bash
# In the UI: Regions & nodes → Join token
cd agent && cargo build --release
export NORIX_CONTROL_PLANE_URL=http://127.0.0.1:8080
export NORIX_JOIN_TOKEN='…'          # one-time token from UI
export NORIX_NODE_NAME="$(hostname -s)"
export NORIX_AGENT_WORKDIR=/tmp/norix-agent-dev
./target/release/norix-agent
```

Or use [`scripts/install-agent.sh`](scripts/install-agent.sh) with `--supervise none` / `--foreground`.

Confirm **Nodes** shows the agent `online` with `dockerSocket: true` before Git builds.

### 5. Single binary (embedded UI)

```bash
make build
./control-plane/bin/norix-control-plane
# → http://127.0.0.1:8080
```

| Service | URL |
|---|---|
| Dashboard (Vite) | http://127.0.0.1:5173 |
| Control plane | http://127.0.0.1:8080/healthz · `/status` |
| Postgres | `127.0.0.1:5432` |
| Caddy (lab) | http://127.0.0.1:8088 · https://127.0.0.1:8443 · admin `:2019` |
| Registry (zot) | `127.0.0.1:5000` |

Do not commit `.env`, join tokens, or `NORIX_BUILD_SECRETS_KEY`.

## Test loop (what CI runs)

```bash
# API
cd control-plane && gofmt -l . && go test ./...

# UI
cd web && bun install --frozen-lockfile && bun run lint && bun run build

# Agent
cd agent && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test

# CLI (Rust, ADR-005)
cd cli && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test

# MCP server (Rust)
cd mcp && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test

# Terraform provider (Go)
cd terraform-provider-norix && make test

# Protos (if you change proto/)
make proto-lint
buf breaking --against ".git#ref=origin/main"
```

**Screenshots.** CI compares every page of the panel with a saved image, on a computer and on a phone (#601). It needs no server: the data is in `web/e2e/sample.ts`. With Docker:

```bash
web/scripts/screens.sh            # what changed; the images are in web/screens-report
web/scripts/screens.sh --update   # you wanted that change: save the new images and commit them
```

Look at each new image before you commit it. A new page goes in `PAGES`, in `web/e2e/sample.ts`.

**Website.** Its text is in `site/build.mjs` and `site/screens.json`, and its guides come from `docs/user`. The captures come from the built panel, with the same sample data:

```bash
cd web && bun run build && node scripts/site-shots.mjs   # or only some: site-shots.mjs home nodes
cd ../site && bun install && bun run build               # the site, in site/dist
```

Look at each capture before you commit it.

Quick smoke after services are up:

```bash
curl -sf http://127.0.0.1:8080/healthz
curl -sf http://127.0.0.1:8080/status | jq .
```

### Required status checks on `main`

Do not merge before these jobs of [`.github/workflows/ci.yml`](.github/workflows/ci.yml) pass. GitHub does not enforce it yet: `main` has no branch protection.

| Required check |
|---|
| Alerts of the service objectives (#480) |
| Browser E2E (#314) |
| Build Control Plane (Go) |
| Build Rust Agent |
| Build Rust CLI |
| Build Rust MCP server |
| Build Terraform provider |
| Build Web Dashboard |
| Compose example (#35) |
| Footprint and benchmark (#43) |
| Install and app domains smoke (#518) |
| k6 health smoke (#40) |
| Logs, secrets, audit, identity and replica with real programs |
| Managed databases smoke (#511, |
| Micro-VM rootfs + smoke (#46) |
| Multi-node E2E (#37) |
| Patroni failover (#52) |
| PostgreSQL migrations and RLS |
| Railpack example builds (#18) |
| Screenshots of every page (#601) |
| SDKs of the sandboxes (#416) |
| Security vulnerability scans |
| Upgrade smoke (N-1 → N) |
| Validate Protobuf Contracts |

They run in every pull request. If you add or rename a job, update this list.

## Pull requests

1. Branch from `main`; target **`main`**.
2. Fill the PR template (Summary, Issue, Test plan, **Cómo probarlo**).
3. Title format: `type(#issue): short imperative summary`  
   (`fix` · `feat` · `docs` · `chore` · `refactor`)
4. Wait for CI (protos → DB/RLS + web + agent + security → control-plane).

Examples: `fix(#59): …` · `docs(#66): …` · `feat(#73): …`

## Collaborators & contributors (GitHub)

**Contributors** (anyone with commits/PRs merged) appear automatically on:

- Repo Insights → Contributors  
- The [Contributors](README.md#contributors) section in the README  

**Collaborators** (write access to the repo) are managed by maintainers:

1. GitHub → **Settings** → **Collaborators** → **Add people**
2. Invite by username (role: Write for regular contributors)
3. They must **accept** the email/invitation  

Being a collaborator ≠ automatic README credit; merged PRs create contributor credit. Maintainers may also list people under Collaborators in the README.

## Docs

- Map: [`docs/README.md`](docs/README.md)
- Status / vision / backlog: [`docs/ESTADO_Y_PLAN_V1.md`](docs/ESTADO_Y_PLAN_V1.md) · [`VISION.md`](VISION.md) · [`ISSUES.md`](ISSUES.md)
- Ops: [`docs/runbooks/`](docs/runbooks/)
- Security: [`SECURITY.md`](SECURITY.md) (private reports)

## License

By contributing, you agree your contributions are licensed under the [Apache License 2.0](LICENSE).
