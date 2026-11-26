# Control plane

The control plane is the server-side core of Norix. It exposes the Connect RPC API, owns the PostgreSQL database, performs migrations, and enforces auth and RLS.

## Responsibilities

- **Identity and access:** first-admin bootstrap, login, sessions, TOTP, OIDC and SAML SSO, personal access tokens, teams and RBAC.
- **Resources:** projects, environments, workloads, variable stores, managed databases, domains, sandboxes, Wasm functions and previews.
- **Scheduling and reconcile:** placement across nodes (spread / binpack, zones, KVM), desired state served to agents, cordon/drain and two-phase delete.
- **Builds:** Git builds dispatched to nodes, GitHub push webhooks and PR previews.
- **Edge and network:** domain routing plans for Caddy, ACME, WireGuard mesh.
- **Operations:** migrations, backups and restore, alerts, notifications, audit and usage export, Prometheus metrics, autoscaler.
- **Lifecycle:** `check`, `update` and `uninstall` subcommands for bare installs.

## Local run

Create the environment file:

```bash
cp .env.example .env
```

Then edit the values to match your local PostgreSQL deployment, and set an encryption key for stored secrets: the server refuses to start without it. For example:

```dotenv
DATABASE_URL=postgres://norix_app:change-me-local@127.0.0.1:5432/norix?sslmode=disable
MIGRATION_DATABASE_URL=postgres://norix:change-me-local@127.0.0.1:5432/norix?sslmode=disable
HTTP_ADDR=:8080
NORIX_BUILD_SECRETS_KEY=<output of: openssl rand -hex 32>
# local only, stores TOTP/WireGuard secrets in plaintext:
# NORIX_ALLOW_INSECURE_DEV_SECRETS=1
```

Start PostgreSQL manually or use Docker Compose from the repo root:

```bash
cd ..
docker compose --env-file .env -f deploy/norix/docker-compose.yml up -d postgres
```

Then run the control plane:

```bash
cd control-plane
go run ./cmd/server
```

Or use migration-only mode in CI or release scripts. Migrations must run as the **owner** role, never as `norix_app` (see [`MIGRATION_PERMISSIONS.md`](../docs/runbooks/MIGRATION_PERMISSIONS.md)):

```bash
MIGRATION_DATABASE_URL=postgres://norix:change-me-local@127.0.0.1:5432/norix?sslmode=disable \
  go run ./cmd/server -migrate-only
```

## Lifecycle subcommands (bare installs)

```text
norix-control-plane check                           # version, DB and local /healthz
norix-control-plane update [--version TAG]          # download release, verify SHA256SUMS, replace, restart
norix-control-plane uninstall [--purge] [--purge-db]
```

## Health check and embedded UI

```bash
curl http://127.0.0.1:8080/healthz
# ok

# SPA (after make embed-web / Docker build)
curl -I http://127.0.0.1:8080/
```

Build the UI into the binary from the repo root with `make build`.

## Important security notes

- The server stores only hashes of tokens and password hashes.
- The public login and bootstrap endpoints are rate limited.
- PostgreSQL RLS is enabled and forced on tenant tables. **Known gap:** most handlers currently use the owner-role pool, so RLS is not enforced when that role is a superuser; see [#365](https://github.com/D2LE2/norix/issues/365).
- The server does not accept a JWT as trusted input; it uses the session table and current token hash as the source of truth.
