# Contribuir a Norix

Gracias por ayudar. Norix es open source bajo Apache-2.0. Preferimos cambios pequeños y fáciles de revisar.

**English:** [`CONTRIBUTING.md`](CONTRIBUTING.md) · [`README.md`](README.md)  
**Mapa de docs:** [`docs/README.es.md`](docs/README.es.md)

Instalación en VPS: [Instalar](README.es.md#instalar). Este archivo es para quien **desarrolla** en el monorepo.

**En qué trabajar:** [`ISSUES.md`](ISSUES.md) o [issues](https://github.com/D2LE2/norix/issues) — prioriza **P0** / **good first issue**.

## Requisitos (local)

| Herramienta | Notas |
|---|---|
| Git | Para clonar de GitHub |
| Docker | Postgres y, si quieres, todo el stack |
| Go | La versión de CI (ver `.github/workflows/ci.yml` y `go.mod`) |
| [Bun](https://bun.sh) 1.4.5 | Panel. La versión está en `web/package.json` |
| Node.js 22 | Solo para las pruebas de navegador: el soporte de Bun en Playwright es nuevo |
| Rust 1.88 | Agent y CLI (`agent/`, `cli/`; `rustup toolchain install 1.88.0`). La CLI es Rust: [ADR-005](docs/adr/ADR-005-rust-cli.md) |
| `buf` (opcional) | Revisa y genera los protos: obligatorio si tocas `proto/` |
| `curl` | Comprobaciones rápidas |

## Gitflow (solo `main`)

| Rama | Para qué |
|---|---|
| `main` | La rama por defecto y el **único** destino de los PR |
| `feature/*`, `fix/*`, `docs/*`, `chore/*` | Ramas cortas que salen **de `main`** |
| Etiquetas `v*` | Releases |

```text
issue → rama desde main → PR → main → (opcional) tag v*
```

1. Comenta en el issue que lo tomas.
2. `git fetch origin && git checkout main && git pull`
3. `git checkout -b docs/123-slug` (o `fix/` / `feat/` / `chore/`)
4. Implementa y prueba en local.
5. PR **a `main`**, plantilla [`.github/PULL_REQUEST_TEMPLATE.md`](.github/PULL_REQUEST_TEMPLATE.md), `Fixes #N`.

## Desarrollo local (camino completo)

### 1. Clone y lab (contenedores)

```bash
git clone https://github.com/D2LE2/norix.git && cd norix
git checkout main
./scripts/dev-up.sh
# copia .env si faltan, levanta postgres + pebble + caddy + registry,
# aplica migraciones; NO arranca CP / UI / agent
# bajar: ./scripts/dev-down.sh   # --volumes borra datos
```

Flags: `--minimal` (solo postgres), `--no-registry`, `--no-migrate`.
Preflight: Docker obligatorio; `wasmtime` / KVM / hypervisors / WireGuard solo avisan.

Equivalente manual (solo postgres):

```bash
cp .env.example .env
cp control-plane/.env.example control-plane/.env
cp web/.env.example web/.env
docker compose --env-file .env -f deploy/norix/docker-compose.yml up -d postgres
```

El control plane no arranca sin una clave de cifrado para los secretos. `dev-up.sh` la genera; en el camino manual, defínela tú:

```bash
sed -i "s/^NORIX_BUILD_SECRETS_KEY=.*/NORIX_BUILD_SECRETS_KEY=$(openssl rand -hex 32)/" control-plane/.env
# alternativa solo para local (guarda secretos TOTP/WireGuard en claro): NORIX_ALLOW_INSECURE_DEV_SECRETS=1
```

### 2. Control plane (host — no lo arranca `dev-up`)

```bash
cd control-plane && set -a && . ./.env && set +a && go run ./cmd/server
# → http://127.0.0.1:8080/healthz  y  /status
```

### 3. Dashboard (otra terminal)

```bash
cd web && bun install && bun run dev --host 127.0.0.1 --port 5173
# → http://127.0.0.1:5173  (la API va por el proxy de Vite / CORS)
```

Abre el panel → crea el **primer administrador** → crea un proyecto.

### 4. Agent en la misma máquina (opcional, para desplegar de verdad)

Necesita el socket de Docker en el host.

```bash
cd agent && cargo build --release
export NORIX_CONTROL_PLANE_URL=http://127.0.0.1:8080
export NORIX_JOIN_TOKEN='…'   # de un solo uso: Nodos → Crear token de join
export NORIX_NODE_NAME="$(hostname -s)"
export NORIX_AGENT_WORKDIR=/tmp/norix-agent-dev
./target/release/norix-agent
```

También puedes usar [`scripts/install-agent.sh`](scripts/install-agent.sh) con `--supervise none` o `--foreground`.

Antes de construir desde Git: nodo `online` y `dockerSocket: true` (ver [BARE_INSTALL](docs/runbooks/BARE_INSTALL.es.md#un-worker-online-no-acepta-builds-git)).

### 5. Binario único (con el panel dentro)

```bash
make build
./control-plane/bin/norix-control-plane
# → http://127.0.0.1:8080
```

| Servicio | URL |
|---|---|
| UI Vite | http://127.0.0.1:5173 |
| API | http://127.0.0.1:8080/healthz · `/status` |
| Postgres | `127.0.0.1:5432` |
| Caddy (lab) | http://127.0.0.1:8088 · https://127.0.0.1:8443 · admin `:2019` |
| Registry (zot) | `127.0.0.1:5000` |

No subas `.env`, tokens de join ni `NORIX_BUILD_SECRETS_KEY`.

## Pruebas (como CI)

```bash
cd control-plane && gofmt -l . && go test ./...
cd web && bun install --frozen-lockfile && bun run lint && bun run build
cd agent && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test
cd cli && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test
cd mcp && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test
cd terraform-provider-norix && make test

# Protos (si cambias proto/)
make proto-lint
buf breaking --against ".git#ref=origin/main"
```

**Capturas.** La CI compara cada página del panel con una imagen guardada, en ordenador y en teléfono (#601). No necesita servidor: los datos están en `web/e2e/sample.ts`. Con Docker:

```bash
web/scripts/screens.sh            # qué ha cambiado; las imágenes están en web/screens-report
web/scripts/screens.sh --update   # el cambio es el que querías: guarda las imágenes nuevas y haz commit
```

Mira cada imagen nueva antes del commit. Una página nueva se añade a `PAGES`, en `web/e2e/sample.ts`.

**Web.** Sus textos están en `site/build.mjs` y `site/screens.json`, y sus guías vienen de `docs/user`. Las capturas salen del panel construido, con los mismos datos de ejemplo:

```bash
cd web && bun run build && node scripts/site-shots.mjs   # o solo algunas: site-shots.mjs home nodes
cd ../site && bun install && bun run build               # la web, en site/dist
```

Mira cada captura antes del commit.

Comprobación rápida con los servicios en marcha:

```bash
curl -sf http://127.0.0.1:8080/healthz
curl -sf http://127.0.0.1:8080/status | jq .
```

### Comprobaciones obligatorias en `main`

No mezcles un PR antes de que pasen estos trabajos de [`.github/workflows/ci.yml`](.github/workflows/ci.yml). GitHub todavía no lo impide: `main` no tiene protección de rama.

| Comprobación |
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

Se ejecutan en cada pull request. Si añades uno o cambias su nombre, actualiza esta lista.

## Pull requests

1. Rama desde `main`, con destino **`main`**.
2. Rellena la plantilla (resumen, issue, pruebas y **Cómo probarlo**).
3. Título: `tipo(#issue): resumen corto en inglés` (`fix` · `feat` · `docs` · `chore` · `refactor`).
4. Espera a que pase CI.

Ejemplos: `fix(#59): …` · `docs(#66): …` · `feat(#73): …`

## Colaboradores y contributors

- **Contributors:** quien tiene commits o PR mezclados aparece solo en Insights → Contributors y en el README ([Contribuidores](README.es.md#contribuidores)).
- **Collaborators (permiso de escritura):** quien mantiene el proyecto invita en GitHub → **Settings** → **Collaborators** → **Add people**. Hay que **aceptar** la invitación.

Ser collaborator no te añade al README: eso lo hacen los PR mezclados.

## Docs

- Mapa: [`docs/README.es.md`](docs/README.es.md)
- Estado y plan: [`docs/ESTADO_Y_PLAN_V1.md`](docs/ESTADO_Y_PLAN_V1.md) · [`VISION.md`](VISION.md) · [`ISSUES.md`](ISSUES.md)
- Operación: [`docs/runbooks/`](docs/runbooks/)
- Seguridad: [`SECURITY.es.md`](SECURITY.es.md) (avisos en privado)

## Licencia

Aportes bajo [Apache License 2.0](LICENSE).
