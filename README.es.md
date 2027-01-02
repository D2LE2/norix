<h1 align="center">Norix</h1>

<p align="center">
  Plano de control PaaS open source y autoalojable.<br>
  Apúntalo a un repo Git o a una imagen de contenedor: construye, programa, enruta y sirve tu app con TLS.<br>
  Se gestiona desde el dashboard web; los agentes y el proxy de borde corren en tus propios servidores.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue" alt="License" /></a>
  <a href="VERSION"><img src="https://img.shields.io/badge/version-1.0.0-0b7285" alt="Version" /></a>
  <a href="README.md"><img src="https://img.shields.io/badge/lang-English-0b7285" alt="English README" /></a>
</p>

<p align="center">
  <a href="#instalar">Instalar</a> ·
  <a href="docs/user/es/README.md">Guía de usuario</a> ·
  <a href="#cómo-funciona">Cómo funciona</a> ·
  <a href="#para-colaboradores">Colaboradores</a> ·
  <a href="#contribuidores">Contribuidores</a> ·
  <a href="CONTRIBUTING.es.md">Contribuir</a>
</p>

> La [guía de usuario](docs/user/es/README.md) está completa en español. In English: [`README.md`](README.md).

---

## Instalar

Norix corre en un VPS Linux que controlas. **Un comando** instala el control plane. Elige modo:

| Modo | Comando | ¿Necesita Docker? |
|---|---|---|
| **Docker** (default) | `… \| bash` | Sí — instala Engine si falta; panel + Postgres en Compose; este host puede correr workloads vía `docker.sock` |
| **Bare** | `… \| bash -s -- --mode bare` | No — Postgres del sistema + binario verificado (SHA256 y firma) + systemd. Añade Docker/agent después para contenedores |

Hasta que exista `get.norix.dev`, el installer se sirve desde este repo de GitHub.

### Verificar binarios del release (bajar → verificar → ejecutar)

El installer bare y `install-agent.sh` comprueban **SHA256SUMS** y la firma de **cosign**, y se detienen si algo no coincide o no se puede descargar. Si el servidor no tiene `cosign`, descargan una versión fija (unos 100–150 MB), comprueban su hash y la borran al terminar. Flujo manual:

```bash
TAG=v1.0.0
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
ASSET=norix-control-plane-linux-${ARCH}

curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/${ASSET}"
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/SHA256SUMS"
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/${ASSET}.cosign.bundle"

sha256sum -c SHA256SUMS --ignore-missing   # debe pasar

# Necesita cosign: https://docs.sigstore.dev/cosign/system_config/installation/
cosign verify-blob \
  --bundle "${ASSET}.cosign.bundle" \
  --certificate-identity-regexp '^https://github[.]com/D2LE2/norix/[.]github/workflows/release[.]yml@.*' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  "${ASSET}"

sudo install -m 755 "${ASSET}" /usr/local/bin/norix-control-plane
```

Solo para compilaciones propias: `NORIX_SKIP_CHECKSUM=1` (con `NORIX_BINARY_FILE` local) o `NORIX_SKIP_COSIGN=1` / `--skip-cosign`. No usar en producción.

### Modo Docker

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0 bash
```

### Modo bare (sin Docker en el panel)

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0 bash -s -- --mode bare
```

Labs / contenedores sin systemd:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0 bash -s -- --mode bare --supervise none
```

Opcional: `--port 8000`, `--public-url https://norix.example.com`, y `--panel-domain norix.example.com --acme-email tu@example.com` para poner el panel detrás de Caddy con HTTPS automático ([TLS en producción](docs/user/es/production-tls.md)). Volver a ejecutar el instalador es idempotente y conserva la configuración existente.

Guía bare (TLS, upgrades): [`docs/runbooks/BARE_INSTALL.md`](docs/runbooks/BARE_INSTALL.es.md).

Ambos modos imprimen una URL tipo `http://TU_IP:8000`. Crea el **primer admin** con el **token de instalación** que muestra el instalador, por HTTPS o por un túnel SSH ([Primeros pasos](docs/user/es/getting-started.md)).

```bash
curl -sf http://127.0.0.1:8000/healthz
```

Para seguir los cambios aún no publicados, usa `NORIX_REF=main`.

> Los comandos instalan la última versión publicada. La documentación de `main` puede describir cambios que todavía no se han publicado: están en **Unreleased**, en el [`CHANGELOG.md`](CHANGELOG.md).

### Añadir nodos worker

Crea un join token en **Nodos** y luego, en cada worker:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0/scripts/install-agent.sh \
  | bash -s -- --control-plane https://norix.example.com --token '…'
# auto: systemd en VPS real; nohup en labs sin systemd
```

**Importante:** el control plane bare puede vivir sin Docker, pero los **workers necesitan Docker (o containerd)** para builds Git y contenedores. Si los nodos están `online` pero DeployFromGit falla, revisa `docker_socket` / `containerd_socket`.


---

## Cómo funciona

Apunta Norix a un origen (una **imagen de contenedor** o un **repo Git**) y recorre este ciclo de principio a fin:

1. **Declarar.** Creas un proyecto y un workload en el dashboard o con la CLI (imagen, puerto, réplicas, estrategia de scheduling, URL Git opcional).
2. **Construir (Git).** Un nodo online clona el repo, detecta un `Dockerfile` / `Containerfile` o un `compose.yaml`, construye la imagen y, si se configura, la sube a un registry.
3. **Programar.** El control plane reparte las réplicas entre los workers online y no acordonados (spread / binpack, zonas, filtro KVM).
4. **Reconciliar.** Los agentes (o el runtime local embebido) aplican las acciones deseadas `run` / `stop` hasta que el estado observado coincide.
5. **Enrutar y TLS.** Los dominios se publican a través del proxy Caddy que arranca el instalador, con un certificado de Let's Encrypt para los nombres públicos.
6. **Operar.** Heartbeats, métricas, backups, alertas y notificaciones por proyecto (webhook / Slack / Discord / email). Cordon/drain evacúa los workloads antes de reprogramarlos.

Al borrar un workload se marca como **deleting**, se detiene el contenedor en su nodo y después se purga la fila, para no dejar contenedores huérfanos.


---

## Interfaces

- **Dashboard web**: proyectos, workloads, nodos (cordon/drain/zonas), dominios y operaciones.
- **API Connect RPC / protobuf**: `proto/v1`, compartida por Go, TypeScript, el agente y la CLI en Rust.
- **CLI en Rust (`norix`)**: deploy, logs, nodos, rollback y sandboxes (beta) contra la misma API ([guía](docs/user/es/cli.md), [ADR-005](docs/adr/ADR-005-rust-cli.md)).
- **Asistentes de IA (MCP)**: el panel sirve MCP en `/mcp`; `norix-mcp` queda para programas locales ([guía](docs/user/es/mcp.md)).
- **Provider de Terraform**: proyectos y workloads como código ([guía](docs/user/es/terraform.md)).
- **Agente en Rust**: enrolamiento, heartbeat, builds, reconcile, aplicación de edge y mesh.


---

## Base de datos y seguridad (RLS)

Todas las tablas con datos de tenant tienen row-level security (RLS) de Postgres activado y forzado, y cada transacción fija el tenant. El control plane usa dos cadenas de conexión:

- **`MIGRATION_DATABASE_URL` (rol owner)**: aplica las migraciones al arrancar, hace los backups y debe ser dueño de la base de datos (normalmente el `POSTGRES_USER` del stack Compose). Si no se define, las migraciones usan `DATABASE_URL`, lo que solo funciona cuando ese rol es dueño del esquema (desarrollo local).
- **`DATABASE_URL` (rol de aplicación, `norix_app`)**: rol restringido al que se aplican las políticas RLS.

> **Advertencia:** nunca apuntes `DATABASE_URL` al rol owner.

> Las peticiones se ejecutan como `norix_app`. Lo que empieza antes de conocer el tenant (iniciar sesión, buscar una sesión o un nodo por su token) y las tareas de fondo se ejecutan como `norix_system`, un rol que crea el control plane y que solo ve todos los tenants mientras no se ha fijado ninguno. Ninguno de los dos es superusuario ni puede saltarse RLS. Detalles: [`docs/runbooks/MIGRATION_PERMISSIONS.md`](docs/runbooks/MIGRATION_PERMISSIONS.es.md).


---

## Características

| | |
|---|---|
| **De Git a la app** | Detecta `Dockerfile` / `Containerfile`, usa Compose si no hay, y muestra los logs del build en el panel |
| **Desplegar una imagen** | Imágenes públicas (por ejemplo `nginx:alpine`), con un puerto que asigna Norix |
| **Varias copias** | Reparto spread / binpack, zonas, afinidad y KVM para las micro-VM |
| **Cordon / drain** | Un servidor deja de recibir apps, o las mueve a otros en orden |
| **Dominios y TLS** | Proxy Caddy con certificados ACME para HTTPS |
| **Operación** | Backups de Postgres, métricas de los nodos y avisos por proyecto (webhook, Slack, Discord, correo) de `deploy.*`, `node.down` y `backup.failed` |
| **Organizaciones** | RLS de Postgres, sesiones y roles (owner / admin / member) |
| **Identidad** | OIDC y TOTP, opcionales |
| **Bases de datos** | PostgreSQL, MySQL, MariaDB y Redis con copias automáticas y comprobadas. Una PostgreSQL puede tener una [réplica viva](docs/user/es/databases.md#una-réplica-viva-en-otro-servidor) en otro servidor (beta) |
| **Servicios** | [25 apps listas](docs/user/es/app-templates.md), como WordPress o Nextcloud, con la base de datos que necesitan |
| **Sandboxes** (beta) | Un sitio temporal para el código que escribe un agente de IA, [en una micro-VM o con gVisor](docs/user/es/sandboxes.md), con copias, plantillas y reglas |
| **Integraciones** (beta) | [Logs](docs/user/es/log-drains.md) y [auditoría](docs/user/es/audit-export.md) fuera de Norix, [secretos de Vault o AWS](docs/user/es/external-secrets.md) y [nubes sin una clave guardada](docs/user/es/workload-identity.md) |
| **SDK** | Clientes mínimos y experimentales de TypeScript, Python y Go en [`sdk/`](sdk/) |

---

## Dónde funciona

- En cualquier VPS o servidor físico con Linux (amd64 / arm64)
- En varios servidores: un control plane y un agent en cada worker ([guía de 3 servidores](docs/runbooks/BETA1_3NODE_INSTALL.md))

---

## Estado

**1.0.0**: desde esta versión, un cambio que rompe la API necesita una 2.0. La [tabla de lo que está listo](VISION.md#3-honest-status-feature-maturity) dice qué partes son estables y cuáles beta o experimentales. Nadie de fuera del proyecto ha revisado todavía su seguridad. Detalle: [`docs/ESTADO_Y_PLAN_V1.md`](docs/ESTADO_Y_PLAN_V1.md).


---

## Estructura del repositorio

| Ruta | Rol |
|---|---|
| `control-plane/` | Servidor Connect en Go, migraciones, scheduler, runtime local |
| `web/` | Dashboard React + Vite (embebido en los builds de producción) |
| `agent/` | Agente de nodo en Rust |
| `cli/` | CLI en Rust (`norix`) |
| `mcp/` | Servidor MCP en Rust (`norix-mcp`) |
| `terraform-provider-norix/` | Provider de Terraform (Go) |
| `sdk/` | SDKs mínimos y experimentales (Go, Python, TypeScript) |
| `deploy/norix/` | Stacks Compose de producción y desarrollo |
| `scripts/` | Instaladores (`get-norix.sh`, `install-agent.sh`) y utilidades de CI |
| `docs/` | Documentación; empieza por [`docs/README.es.md`](docs/README.es.md) |


---

## Para colaboradores

| Recurso | Uso |
|---|---|
| [`docs/user/es/`](docs/user/es/README.md) | **Documentación oficial** para usuarios de la plataforma |
| [`CONTRIBUTING.es.md`](CONTRIBUTING.es.md) | Gitflow (`main`), setup local, PRs |
| [`docs/README.es.md`](docs/README.es.md) | Mapa de toda la documentación |
| [`ISSUES.md`](ISSUES.md) | Cómo encontrar trabajo: milestones, epics y labels |
| [`VISION.md`](VISION.md) | Madurez de features + roadmap |
| [`docs/ESTADO_Y_PLAN_V1.md`](docs/ESTADO_Y_PLAN_V1.md) | Estado vs plan S0–S22 |

**Flujo:** tomar un issue → rama desde `main` → PR a `main`.

**Local (resumen):** Postgres (`deploy/norix` compose) → `go run` control-plane `:8080` → Vite `:5173` → (opcional) agent con join token. Detalle en CONTRIBUTING.es.

Buenos puntos de entrada: labels **good first issue** y **priority/P0**.


---

## Contribuidores

<a href="https://github.com/D2LE2/norix/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=D2LE2/norix" alt="Contribuidores de Norix" />
</a>

| GitHub | Rol |
|---|---|
| [@xiron902224](https://github.com/xiron902224) | Maintainer |
| [@Golden007-prog](https://github.com/Golden007-prog) | Colaborador |

Para aparecer: mergear un PR a `main` y/o aceptar invitación en **Settings → Collaborators**. Ver [`CONTRIBUTING.es.md`](CONTRIBUTING.es.md#colaboradores-y-contributors).


---

## Seguridad

Reporta vulnerabilidades **en privado** a los maintainers — no en issues públicos. Política: [`SECURITY.es.md`](SECURITY.es.md).

El modo Docker monta el socket de Docker del host en el **agent** (no en el control plane): trata ese VPS como de confianza ([docker-socket.md](docs/user/es/docker-socket.md)).


---

## Licencia

[Apache License 2.0](LICENSE).

