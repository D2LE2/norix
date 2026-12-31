# Estructura de carpetas y arquitectura de Norix

Este documento es un mapa del monorepo para quien empieza a contribuir. Explica qué es cada carpeta y cada archivo versionado, para qué sirve y cómo encajan las piezas. Está basado en el código de la rama actual (noviembre de 2026).

Este documento no repite las reglas de diseño. Para eso, lee:

- [ARQUITECTURA_Y_BUENAS_PRACTICAS.md](./ARQUITECTURA_Y_BUENAS_PRACTICAS.md): dónde colocar código nuevo y qué reglas sigue cada capa.
- [Las ADR](./adr/): por qué se tomaron las decisiones de stack, autenticación del agente, CLI en Rust, etc.
- [VISION.md](../VISION.md): la matriz de madurez de cada capacidad (Stable, Beta, Experimental).

> **Dos avisos que conviene tener presentes desde el principio**
>
> - **Dos pools con roles distintos (#365).** Los handlers usan `AppPool()` (`norix_app`), siempre bajo RLS. `SystemPool()` (`norix_system`) es solo para lo que ocurre antes de conocer el tenant y para las tareas de fondo. Si una función nueva no llama a `db.WithTenant`, con `AppPool()` no verá ninguna fila. Ver [MIGRATION_PERMISSIONS.md](./runbooks/MIGRATION_PERMISSIONS.md).
> - **Micro-VM y Wasm son Experimental.** El código existe (agente y control plane), pero no se debe contar con él en producción. Ver la matriz en [VISION.md](../VISION.md).

## Índice

1. [Visión general de la arquitectura](#1-visión-general-de-la-arquitectura)
2. [Árbol de carpetas](#2-árbol-de-carpetas)
3. [Componentes, archivo por archivo](#3-componentes-archivo-por-archivo)
4. [Contratos y generación de código](#4-contratos-y-generación-de-código)
5. [Configuración](#5-configuración)
6. [Cómo moverse por el código](#6-cómo-moverse-por-el-código)
7. [Documentos relacionados](#7-documentos-relacionados)

---

## 1. Visión general de la arquitectura

Norix es un PaaS autoalojado. Tiene un **control plane** central (Go) que guarda el estado deseado en PostgreSQL, y **agentes** (Rust) en cada servidor que leen ese estado deseado, lo aplican en el host y devuelven el estado observado. El panel web, la CLI, el servidor MCP, el provider de Terraform y los SDK son clientes de la misma API Connect RPC.

### Componentes

| Componente | Lenguaje | Carpeta | Papel |
|---|---|---|---|
| Control plane | Go | `control-plane/` | API Connect RPC bajo `/api`, endpoints HTTP auxiliares, migraciones, scheduler, bucles de fondo (limpieza, alertas, autoscaler), sirve la SPA embebida. |
| PostgreSQL | SQL | `control-plane/internal/db/migrations/` | Única fuente de verdad: organizaciones, usuarios, sesiones, proyectos, workloads, réplicas, builds, nodos, dominios, auditoría… Con RLS por `organization_id`. |
| Panel web | React 19 + Vite + TypeScript | `web/` | Dashboard. Usa los clientes generados en `web/src/gen` contra `/api`. En producción se embebe en el binario del control plane. |
| Agente | Rust | `agent/` | Se enrola con un join token, envía heartbeats, hace long-poll del estado deseado y lo aplica: contenedores (Docker/nerdctl), builds Git, stacks Compose, Caddy, WireGuard/nftables, Wasm, micro-VM. |
| Edge | Caddy | (proceso externo) | Proxy inverso y TLS/ACME. El agente lo configura por su API de administración (`/load`). |
| CLI `norix` | Rust | `cli/` | Línea de comandos para operadores. |
| MCP `norix-mcp` | Rust | `mcp/` | Servidor MCP por stdio para clientes de IA (deploy, status, logs, rollback, scale). |
| Provider Terraform | Go | `terraform-provider-norix/` | Proyectos, workloads, dominios, nodos y join tokens como código. |
| SDK | Go, Python, TS | `sdk/` | Clientes mínimos (Experimental). |

### Diagrama

```mermaid
flowchart LR
  subgraph Clientes
    WEB["Panel web (React)<br/>web/src/api/clients.ts"]
    CLI["CLI norix (Rust)"]
    MCP["norix-mcp (Rust)"]
    TF["Terraform provider / SDKs"]
  end

  subgraph CP["Control plane (Go) - control-plane/cmd/server"]
    API["Connect RPC /api/v1.*<br/>internal/api"]
    HTTP["HTTP: /hooks, /auth/oidc, /auth/saml,<br/>/api/ops, /metrics, /api/shell/ws"]
    BG["Bucles del líder (ha.RunElection):<br/>runLeaderCleanup, ops.Start,<br/>localruntime.Start, autoscaler.Start"]
    WATCH["desiredwatch.Hub<br/>(NotifyDesiredChanged)"]
  end

  PG[("PostgreSQL<br/>RLS por organization_id")]

  subgraph Nodo["Cada nodo worker"]
    AG["norix-agent (Rust)"]
    RT["Docker / nerdctl<br/>(runtime.rs, build.rs, compose.rs)"]
    CADDY["Caddy admin API<br/>(edge.rs)"]
    WG["WireGuard + nftables<br/>(network.rs)"]
    WASM["wasmtime (wasm.rs)<br/>Experimental"]
    VM["cloud-hypervisor / firecracker<br/>(microvm.rs) Experimental"]
  end

  WEB -- "Bearer sesión" --> API
  CLI -- "Bearer PAT" --> API
  MCP -- "Bearer PAT" --> API
  TF -- "Bearer PAT" --> API
  API --> PG
  HTTP --> PG
  BG --> PG
  API --> WATCH
  AG -- "EnrollNode (join token)<br/>Heartbeat / WatchDesired / Report*<br/>Bearer token de nodo o mTLS" --> API
  WATCH -. "despierta long-poll" .-> AG
  AG --> RT
  AG --> CADDY
  AG --> WG
  AG --> WASM
  AG --> VM
```

### Cómo se comunican

- **Web → control plane.** `web/src/api/clients.ts` crea un transporte Connect con `baseUrl` = `VITE_NORIX_API_URL` (por defecto `/api`) y un interceptor que añade `Authorization: Bearer <token de sesión>`. En desarrollo, `web/vite.config.ts` hace proxy de `/api`, `/auth`, `/healthz` y `/status` a `127.0.0.1:8080`.
- **Control plane.** `control-plane/cmd/server/main.go` (`newHandler`) registra los servicios Connect (`AuthService`, `ProjectService`, `WorkloadService`, `AgentService`, `MetricsService`, `DatabaseService`, `SandboxService`, `PreviewService`, `WasmService`, `TeamService`) y los monta bajo `/api/`. Añade los interceptores `NewRateLimiter` y `WithAuthentication`, y envuelve todo con `WithCORS` y `WithClientCertFingerprint`. El resto de rutas (`/`) sirve la SPA embebida (`internal/webui`).
- **Agente ↔ control plane.** El agente no usa código generado: `agent/src/client.rs` hace `POST {NORIX_CONTROL_PLANE_URL}/api/v1.AgentService/<Método>` con JSON y la cabecera `Connect-Protocol-Version: 1` (protocolo Connect en JSON). Los `int64` llegan como cadenas; `proto_num.rs` los deserializa. La autenticación es el token de nodo como Bearer, o un certificado de cliente mTLS (ver [ADR-004](./adr/ADR-004-agent-auth.md)).
- **CLI, MCP, Terraform y SDK** hacen lo mismo que el agente (JSON Connect contra `/api/v1.<Servicio>/<Método>`), autenticados con un *personal access token* (`norix_pat_…`).

### Flujo (a): desplegar desde una imagen

1. El usuario crea el workload: `WorkloadService.CreateWorkload` (`internal/api/workloads.go`) → `db.CreateWorkload` (`internal/db/workloads.go`). Antes se comprueban cuotas (`enforceProjectQuota`, `internal/api/quota_guard.go`) y límites (`db.EnsureScaleRoom`).
2. El usuario pulsa *Deploy*: `WorkloadService.Deploy` comprueba sesión y rol (`requireSession`, `requireMutator`), guarda el puerto preferido (`db.SetPreferredHostPort`) y llama a `db.DeployWorkload` (`internal/db/deploy.go`), que delega en `db.DeployWorkloadReplicas` (`internal/db/schedule.go`).
3. `DeployWorkloadReplicas` asegura las filas de `workload_replicas`, elige nodo para cada réplica con `scheduleOneReplica` → `PickScheduledNode` → `scheduler.Select` (`internal/scheduler/scheduler.go`, estrategias spread/binpack, zonas, KVM, nodos cordoned/draining excluidos), reserva puertos de host y deja `desired_action = 'run'` con una `desired_generation` nueva.
4. El handler llama a `NotifyDesiredChanged(nodeID)` (`internal/api/agent.go`), que despierta a través de `desiredwatch.Default` el long-poll `WatchDesired` del agente de ese nodo.
5. El agente recibe la respuesta (`client.watch_desired` o `client.heartbeat`) y ejecuta `apply_desired` (`agent/src/main.rs`). Para runtime `container`, `Runtime::reconcile` (`agent/src/runtime.rs`) decide la acción (`decide_reconcile`), hace `pull`, `run` con etiquetas `norix.*`, límites de memoria y CPU, y evalúa probes (`probes.rs`). Si la estrategia es `rolling`, usa `reconcile_rolling`.
6. El agente informa con `ReportObserved` → `AgentService.ReportObserved` → `db.ApplyObservedWorkloads` (`internal/db/deploy.go`), que actualiza estado, `container_id`, `observed_generation`, logs y estado de probes.

### Flujo (b): desplegar desde Git (build en un nodo)

1. `WorkloadService.DeployFromGit` valida la URL con `gitssrf.ValidateGitURL` (anti-SSRF, `internal/gitssrf`) y llama a `db.CreateBuild` (`internal/db/builds.go`). Este elige un nodo online (`PickOnlineNode`), cifra los secretos de build (`internal/secrets`, [ADR-003](./adr/ADR-003-build-secrets.md)) y crea la fila del build en estado pendiente.
2. `NotifyDesiredChanged(build.AssignedNodeID)` despierta al agente. El snapshot deseado (`loadDesiredSnapshot`, `internal/api/agent_desired.go`) incluye los builds pendientes de ese nodo (`db.ListDesiredBuildsForNode`).
3. En el agente, `apply_desired` lanza `run_build_task` (`agent/src/main.rs`), que usa `BuildSlots` (`agent/src/build.rs`) para limitar la concurrencia (`NORIX_BUILD_CONCURRENCY`) y el tiempo (`NORIX_BUILD_TIMEOUT_SECS`). `run_build` valida la URL otra vez (`gitssrf.rs`), clona, y construye con `build_dockerfile`, `build_compose` o, si no hay Dockerfile ni Compose, `build_railpack`. Si hay registro, publica la imagen.
4. El agente envía `ReportBuild` (con líneas de log) → `db.ApplyObservedBuild`. Si el estado es `succeeded`, se actualiza `image_or_source` del workload y se llama a `DeployWorkload`: a partir de ahí sigue el flujo (a).
5. Los pushes de GitHub entran por `POST /hooks/github/{token}` (`api.GitHubWebhook`, `internal/api/hooks.go`), que verifica la firma HMAC y crea el build. Las PR de GitHub entran por `POST /api/webhooks/github` (`api.GitHubPreviewWebhook`, `internal/api/github_preview_webhook.go`) y crean entornos de *preview*.

### Flujo (c): reconciliación deseado/observado y borrado en dos fases

- **Estado deseado.** Cada réplica tiene `desired_action` (`run`, `stop`, `none`) y `desired_generation`. El snapshot que recibe el agente lo arma `loadDesiredSnapshot`: workloads (`db.ListDesiredWorkloadsForNode`), builds, plan de edge (`db.GetDesiredEdgePlan`), plan de red, plan Wasm, bases de datos gestionadas, stacks Compose y versión deseada del agente. `fingerprintDesired` calcula una huella para saber si algo cambió.
- **Dos canales.** El agente envía `Heartbeat` cada `NORIX_HEARTBEAT_SECS` (10 s por defecto) y, en paralelo, mantiene `WatchDesired` (long-poll de hasta 30 s, `waitForDesiredChange`). Ambos devuelven el snapshot completo. `Heartbeat` además registra métricas (`db.RecordHeartbeat`), reubica réplicas huérfanas (`db.ReclaimDesiredWorkloads`) y builds pendientes (`db.ReclaimPendingBuilds`), y rota el token del nodo si se pidió.
- **Estado observado.** El agente aplica y responde con `ReportObserved`, `ReportBuild`, `ReportEdge`, `ReportNetwork`, `ReportWasm` y `ReportComposeStack`. Cada uno tiene su `db.ApplyObserved*`.
- **Bucle del líder.** Solo una réplica del control plane es líder (`ha.RunElection`, lease en Postgres). El líder ejecuta `runLeaderCleanup` (`cmd/server/main.go`) cada 15 s: `db.MarkStaleNodesOffline`, `db.RescheduleAllOrphans` y `db.PurgeAllDeletingWorkloads`; y cada hora limpia sesiones y estados OIDC caducados.
- **Borrado en dos fases.**
  1. `WorkloadService.DeleteWorkload` → `db.DeleteWorkload` (`internal/db/workloads.go`) marca el workload como `status = 'deleting'` y todas sus réplicas con `desired_action = 'stop'` (las réplicas sin contenedor pasan directamente a `stopped`). Escribe la auditoría `workload.deleting`.
  2. El agente del nodo propietario recibe la acción `stop`, elimina el contenedor y reporta `stopped`. `db.ApplyObservedWorkloads` pone la réplica en `stopped` y `desired_action = 'none'`.
  3. `db.PurgeDeletingWorkloads` (llamado al final de `DeleteWorkload` y en cada ciclo de `runLeaderCleanup` a través de `PurgeAllDeletingWorkloads`) borra la fila solo cuando ninguna réplica sigue con `stop` pendiente ni en un estado distinto de `stopped`, `failed` o `pending`. Así no quedan contenedores huérfanos.
- **Cordon/drain.** `AgentService.CordonNode` y `DrainNode` → `db.SetNodeCordon` / `db.SetNodeDrain`; `RescheduleOrphanReplicas` mueve réplicas de nodos offline o en drenaje (`internal/db/schedule.go`).

### Flujo (d): dominio y TLS a través del edge

1. `WorkloadService.AssignDomain` → `db.AssignDomain` (`internal/db/domains.go`): normaliza el hostname, elige modo TLS (`ChooseTLSMode`), incrementa la generación en `edge_snapshots` y hace *upsert* en `domain_routes` con estado `pending`.
2. El snapshot del nodo incluye el plan de edge (`db.GetDesiredEdgePlan`): rutas hostname → upstream (puerto de host del workload en su nodo, `EdgeUpstreamHost`), CA ACME (`ACMECA`, `NORIX_ACME_CA`) y URL de administración de Caddy (`CaddyAdminURL`, `NORIX_CADDY_ADMIN_URL`).
3. El agente ejecuta `edge::apply_edge` (`agent/src/edge.rs`): hace ping a la API admin de Caddy, guarda la configuración previa, carga la nueva con `POST /load` y, si falla o el upstream no responde, restaura la anterior.
4. El agente envía `ReportEdge` → `db.ApplyObservedEdge`, que pasa las rutas a `active` o `failed` y guarda el snapshot.
5. El panel comparte el proxy con las apps: el agente añade su ruta (`NORIX_PANEL_DOMAIN`, `edge::keep_panel`) y la repone si falta ([production-tls.md](./user/production-tls.md)). Los certificados de plataforma para la malla los emite `internal/network/certs.go` (DNS-01 con lego o autofirmado).

### Flujo (e): autenticación, sesiones, RBAC y RLS

1. **Bootstrap.** La SPA (`web/src/App.tsx`) llama a `AuthService.GetBootstrapStatus`. Si aún no hay owner, muestra `BootstrapForm`. `AuthService.CreateInitialAdmin` (`internal/api/auth.go`) exige transporte seguro (`requireSecureBootstrap` en `bootstrap_guard.go`: HTTPS, loopback o `NORIX_ALLOW_INSECURE_BOOTSTRAP`), el código de instalación (`bootstrap_token.go`), contraseña de 12+ caracteres, la hashea con Argon2 (`auth.HashPassword`, `internal/auth/password.go`), crea organización y owner (`db.CreateInitialOwner`) y abre la primera sesión. También siembra el join token de arranque para el agente de Compose (`db.SeedBootstrapJoinToken`).
2. **Login.** `AuthService.Login` verifica la contraseña, rechaza cuentas SSO, aplica TOTP si está activado o es obligatorio en la organización (`db.ValidateUserTOTP`), genera un token aleatorio (`auth.NewSessionToken`) y guarda solo su hash (`db.CreateSession`, 12 h). La web guarda el token en `sessionStore` (`web/src/features/auth/services/session.ts`). OIDC y SAML usan los handlers HTTP `/auth/oidc/*` y `/auth/saml/*` ([AUTH_OIDC_TOTP.md](./AUTH_OIDC_TOTP.md)).
3. **Cada petición.** `WithAuthentication` (`internal/api/middleware.go`) deja pasar los procedimientos públicos (`Login`, `GetBootstrapStatus`, `CreateInitialAdmin`, `EnrollNode`). Para procedimientos de agente busca el nodo por hash del token (`db.FindNodeByTokenHash`) o por huella del certificado mTLS. Para el resto busca la sesión (`findActiveSession`) o, si no existe, un PAT (`db.FindIdentityByPATHash`), y guarda la identidad en el contexto (`contextWithSession`).
4. **RBAC.** Los handlers llaman a `SessionFromContext`, `requireSession` y, para mutaciones, `requireMutator` (`internal/api/rbac.go`: solo `owner` o `admin`; `member` es de lectura).
5. **RLS.** Cada función de `internal/db` abre una transacción y llama a `db.WithTenant` (`internal/db/tenant.go`), que ejecuta `set_config('app.current_tenant_id', $1, true)`. Las políticas de las migraciones filtran por ese valor. Los handlers usan `AppPool()` (`norix_app`), así que una consulta sin filtro de organización tampoco devuelve filas de otra ([#365](https://github.com/D2LE2/norix/issues/365)).

### Flujo complementario: enrolamiento del agente

1. Un admin crea un join token en *Regions & nodes* (`AgentService.CreateJoinToken` → `db.CreateJoinToken`). El instalador `scripts/install-agent.sh` lo pasa al agente como `NORIX_JOIN_TOKEN`.
2. Al arrancar, `load_or_enroll` (`agent/src/main.rs`) lee `node-state.json` del directorio de trabajo o llama a `EnrollNode` con las capacidades detectadas (`capabilities.rs`). `db.EnrollNode` consume el join token y devuelve un token de nodo, que se guarda en el estado local.
3. Desde ese momento todas las llamadas usan ese token (o mTLS). `RotateNodeToken` hace que el siguiente heartbeat entregue un token nuevo (`RotatedNodeToken`).

### Variantes de despliegue

- **Modo Docker** (por defecto, `scripts/get-norix.sh`): `deploy/norix/docker-compose.prod.yml` con Postgres, control plane y un agente que monta `docker.sock`.
- **Modo bare**: binario + Postgres del sistema + systemd (`deploy/systemd/`), [BARE_INSTALL.md](./runbooks/BARE_INSTALL.md).
- **Runtime embebido** (opcional): con `NORIX_EMBEDDED_RUNTIME=1` y el socket montado (`docker-compose.embedded-runtime.yml`), el control plane reconcilia contenedores él mismo (`internal/localruntime`). Sin esa variable, `localruntime.Start` solo mantiene el inventario del nodo local.

---

## 2. Árbol de carpetas

```text
norix/
├── .github/                    CI (ci.yml), releases (release.yml), chaos nocturno, Dependabot, plantilla de PR
├── agent/                      Agente de nodo en Rust (norix-agent)
├── cli/                        CLI en Rust (norix)
├── control-plane/              Servidor Go: API Connect, migraciones, scheduler, bucles de fondo
├── deploy/                     Stacks Docker Compose, Caddyfiles, Patroni, unidades systemd
├── docs/                       Documentación (guía de usuario, runbooks, ADR, archivo)
├── examples/                   Apps de ejemplo para probar deploys (Go, Node, Python, estático, Compose)
├── images/                     Sitio local para kernels/rootfs de micro-VM (binarios ignorados por git)
├── mcp/                        Servidor MCP en Rust (norix-mcp)
├── proto/v1/                   Contratos protobuf (fuente de la API)
├── scripts/                    Instaladores, desinstaladores, backups, lab local, utilidades de CI
├── sdk/                        SDK mínimos (Go, Python, TypeScript)
├── terraform-provider-norix/   Provider de Terraform (Go)
├── test/                       Pruebas de sistema: multinodo, chaos, carga, malla, micro-VM, Patroni
├── web/                        Panel React + Vite
├── .dockerignore               Exclusiones para builds Docker desde la raíz
├── .env.example                Variables para docker compose en la raíz (Postgres, DSN, HTTP_ADDR)
├── .gitignore                  Archivos ignorados por git
├── buf.gen.yaml                Plugins de generación de código (Go, gRPC, Connect, TS)
├── buf.yaml                    Módulo buf, reglas de lint y de breaking changes
├── CHANGELOG.md                Cambios por versión (sección Unreleased)
├── CONTRIBUTING.md / .es.md    Guía de contribución y entorno local (EN / ES)
├── ISSUES.md                   Cómo encontrar trabajo en GitHub Issues
├── LICENSE                     Apache 2.0
├── Makefile                    Objetivos proto, web, embed-web, build, test, clean
├── README.md / README.es.md    Presentación, instalación, funcionalidades (EN / ES)
├── SECURITY.md                 Política de reporte de vulnerabilidades
├── VERSION                     Versión del producto (se copia al binario Go)
└── VISION.md                   Visión, matriz de madurez y comparativa
```

---

## 3. Componentes, archivo por archivo

Convención: los archivos `*_test.go` (Go), `*.test.ts` (web) y los módulos `mod tests` de Rust son pruebas unitarias del archivo del mismo nombre. No se listan uno por uno salvo cuando aportan algo.

### 3.1 Archivos de la raíz

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `.dockerignore` | Lista de exclusiones | Evita enviar `node_modules`, `target`, etc. al contexto de build Docker. |
| `.env.example` | Plantilla de entorno | Variables para `docker compose --env-file .env` desde la raíz: `POSTGRES_*`, `DATABASE_URL`, `MIGRATION_DATABASE_URL`, `HTTP_ADDR`. |
| `.gitignore` | Reglas de git | Ignora binarios, `dist`, `.env`, etc. |
| `buf.gen.yaml` | Config de `buf generate` | Genera Go (protobuf, gRPC, Connect) en `control-plane/internal/gen` y TypeScript (`protoc-gen-es`) en `web/src/gen`. |
| `buf.yaml` | Módulo buf | Declara `proto/` como módulo; lint `STANDARD` (sin `PACKAGE_VERSION_SUFFIX`); breaking `FILE`. |
| `CHANGELOG.md` | Registro de cambios | Qué entra en cada versión; lo publicado en `main` aún sin release va en *Unreleased*. |
| `CONTRIBUTING.md`, `CONTRIBUTING.es.md` | Guía de contribución | Gitflow (solo `main`), entorno local (Postgres + CP `:8080` + Vite `:5173`), lo que ejecuta la CI. |
| `ISSUES.md` | Guía de backlog | Milestones, etiquetas y cómo elegir una issue. |
| `LICENSE` | Licencia | Apache 2.0. |
| `Makefile` | Tareas | Ver [sección 4](#4-contratos-y-generación-de-código). |
| `README.md`, `README.es.md` | Portada del repo | Instalación (docker/bare), cómo funciona, interfaces, RLS, estado. |
| `SECURITY.md` | Política de seguridad | Cómo reportar vulnerabilidades en privado. |
| `VERSION` | Versión | `1.0.0-rc.1`; `make control-plane` la copia a `internal/version/VERSION` y la inyecta por `-ldflags`. |
| `VISION.md` | Visión y madurez | Matriz Stable/Beta/Experimental por capacidad. |

### 3.2 `.github/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `.github/PULL_REQUEST_TEMPLATE.md` | Plantilla de PR | Pide descripción, issue y la sección "Cómo probarlo". |
| `.github/dependabot.yml` | Dependabot | Actualizaciones de `gomod` (`/control-plane`), `cargo` (`/cli`, `/agent`), `bun` (`/web`) y GitHub Actions. |
| `.github/workflows/ci.yml` | Pipeline de CI | Jobs: validación de protos, migraciones y RLS en Postgres, upgrade smoke N-1→N, pruebas de navegador con agent real, build web, build agente/CLI/MCP, auditoría de seguridad, ejemplos Railpack y Compose, E2E multinodo, failover Patroni, smoke de micro-VM, footprint, k6, build del control plane. |
| `.github/workflows/release.yml` | Pipeline de release | Al hacer push de un tag `v*`: binarios multi-arquitectura (Go, agente, CLI), SBOM, `SHA256SUMS` y firma cosign *keyless*. |
| `.github/workflows/chaos-nightly.yml` | Chaos nocturno | Ejecuta los escenarios de `test/chaos/` cada noche (cron `17 5 * * *`). |

### 3.3 `proto/v1/` (contratos de la API)

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `proto/v1/auth.proto` | `AuthService` | Login, logout, renovación de sesión, usuario actual, bootstrap, PAT. |
| `proto/v1/workload.proto` | `ProjectService` y `WorkloadService` | Proyectos, entornos, workloads, deploy (imagen y Git), builds, Compose, dominios, releases/rollback, variables compartidas, volúmenes, notificaciones, catálogo de apps. Es el contrato más grande (50 RPC). |
| `proto/v1/agent.proto` | `AgentService` | Enrolamiento, heartbeat, `WatchDesired`, `Report*`, nodos (cordon, drain, borrar, rotar tokens/claves, mTLS), red y políticas de egress. También los mensajes `Desired*`/`Observed*`. |
| `proto/v1/metrics.proto` | `MetricsService` | Métricas del clúster, logs (`QueryLogs`, `StreamLogs`), alertas. |
| `proto/v1/database.proto` | `DatabaseService` | Bases de datos gestionadas: listar, crear, borrar, backup, restore. |
| `proto/v1/sandbox.proto` | `SandboxService` | Sandboxes efímeros: crear, ejecutar comandos, destruir. |
| `proto/v1/preview.proto` | `PreviewService` | Entornos de preview por PR. |
| `proto/v1/wasm.proto` | `WasmService` | Funciones Wasm (Experimental). |
| `proto/v1/team.proto` | `TeamService` | Equipos, cuotas y uso, proveedores SSO, TOTP, variables compartidas de organización y equipo. |

### 3.4 `agent/` (agente Rust)

Ver también [agent/README.md](../agent/README.md) y [AGENT_PRODUCTION_CHECKLIST.md](./AGENT_PRODUCTION_CHECKLIST.md).

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `agent/Cargo.toml`, `agent/Cargo.lock` | Manifiesto Rust | Binario `norix-agent` (`src/main.rs`) y dependencias fijadas. |
| `agent/rust-toolchain.toml` | Toolchain | Fija la versión de Rust. |
| `agent/Dockerfile` | Imagen | Imagen del agente para Compose o workers remotos. |
| `agent/.env.example` | Plantilla | Variables de ejemplo para ejecutar en local. |
| `agent/README.md` | Documentación | Variables de entorno, subcomandos, qué reconcilia, límites. |
| `agent/src/main.rs` | Punto de entrada | Subcomandos `check`, `update`, `uninstall`; `load_or_enroll`; bucle de heartbeat y tarea de `WatchDesired` con *backoff*; `apply_desired`, que reparte el snapshot entre los módulos; `run_build_task`. |
| `agent/src/config.rs` | Configuración | `Config::from_env` lee `NORIX_*`; calcula `api_base` (`<url>/api`) y la ruta de `node-state.json`. |
| `agent/src/client.rs` | Cliente de la API | Tipos `Desired*`/`Observed*` (serde), `NodeState` y llamadas `enroll`, `heartbeat`, `watch_desired`, `report_*` vía `post_json` (Connect JSON). Carga identidad mTLS y CA opcionales. |
| `agent/src/proto_num.rs` | Utilidad serde | Acepta `int64`/`int32` como número o cadena (así los codifica protobuf JSON). |
| `agent/src/capabilities.rs` | Detección | CPU, memoria, nivel KVM, runtimes disponibles; se envía al enrolarse y en heartbeats. |
| `agent/src/runtime.rs` | Runtime de contenedores | Detecta Docker o nerdctl, reconcilia workloads (`reconcile`, `reconcile_one`, `reconcile_rolling`), pull/run/rm, redes de proyecto, volúmenes (backup/borrado), logs, IDs en ejecución. |
| `agent/src/probes.rs` | Probes | Interpreta `probe_spec` y evalúa readiness/liveness; serializa el estado. |
| `agent/src/build.rs` | Builds Git | `BuildSlots` (concurrencia y timeout), clonado, build por Dockerfile, Compose o Railpack, BuildKit, push a registro. **No es un *build script* de Cargo.** |
| `agent/src/gitssrf.rs` | Seguridad | Valida URLs Git contra SSRF (igual que `internal/gitssrf` del CP); `NORIX_GIT_SSRF_ALLOWLIST`. |
| `agent/src/compose.rs` | Stacks Compose | Aplica un stack como unidad con `docker compose` en `<workdir>/stacks/<id>/`, override, `.env` temporal, estado y logs; `ReportComposeStack`. |
| `agent/src/compose_model.rs` | Lógica pura de Compose | Genera el override YAML (`ports: !reset []` en servicios internos), parsea la config, genera secretos, rechaza bind mounts fuera del checkout. |
| `agent/src/fsutil.rs`, `private_args.rs` | Secretos | Ficheros 0600 y valores fuera de los argumentos de `docker`. |
| `agent/src/managed_db.rs` | Bases de datos gestionadas | `reconcile_managed_databases`: contenedores Postgres/MySQL/Redis. |
| `agent/src/edge.rs` | Edge | `apply_edge`: configura Caddy por su API admin (`/load`) con rollback. |
| `agent/src/network.rs` | Malla | `apply_network`: escribe `wg-norix.conf`, `norix.nft`, hosts DNS y certificados; aplica con `wg-quick`/`nft` si se pide y revierte si falla. |
| `agent/src/egress.rs` | Límites de salida | `EgressGuard`: tabla `inet norix_egress` de nftables, por la red de Docker de cada proyecto; se repasa cada 5 s y guarda los límites en `network/egress.json`. |
| `agent/src/wasm.rs` | Wasm (Experimental) | `apply_wasm_plan`: descarga `.wasm` (OCI con `oras`, HTTP o local), valida y ejecuta con wasmtime (fuel/memoria, `wasmtime serve`). |
| `agent/src/microvm.rs` | Micro-VM (Experimental) | `reconcile_one`: exige KVM, convierte OCI → ext4, arranca Cloud Hypervisor o Firecracker con TAP y DNAT. |
| `agent/src/jobs.rs` | Tareas programadas | Un contenedor por intento; el contenedor guarda el estado, así que un agente que se reinicia continúa. Avisa al panel antes de empezar, para no ejecutar dos veces. |
| `agent/src/shell.rs` | Web shell | Puente WebSocket con `/api/agent/shell-ws`: `docker exec` permitido o shell del host si `NORIX_NODE_HOST_SHELL` ([ADR-006](./adr/ADR-006-node-web-shell.md)). |
| `agent/src/update.rs` | Auto-actualización | `apply_desired_version` (versión deseada desde el CP), `norix-agent update` y `uninstall`. |

### 3.5 `cli/` (CLI Rust `norix`)

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `cli/Cargo.toml`, `cli/Cargo.lock` | Manifiesto | Binario `norix` (clap). |
| `cli/README.md` | Documentación | Uso de la CLI. Guía de usuario: [cli.md](./user/cli.md). |
| `cli/src/main.rs` | Comandos | `health`, `login`, `projects`, `workloads`, `deploy`, `stop`, `logs`, `env`, `domains`, `nodes`, `rollback`, `releases`, `sandbox`, `doctor`, `completions`. URL por `--api`/`NORIX_API`, token por `--token`/`NORIX_TOKEN`. |
| `cli/src/client.rs` | Cliente HTTP | `ApiClient`: POST Connect JSON a `<api>/api/v1.<Servicio>/<Método>` con Bearer. |
| `cli/src/config.rs` | Configuración local | Directorio de config, lectura y escritura del token, normalización de la URL. |
| `cli/src/doctor.rs` | `norix doctor` | Comprobaciones de solo lectura del host (las mismas que `scripts/install.sh preflight`). |
| `cli/src/output.rs` | Salida | Formatos de salida (`text` por defecto o `json`). |

### 3.6 `mcp/` (servidor MCP `norix-mcp`)

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `mcp/Cargo.toml`, `mcp/Cargo.lock` | Manifiesto | Binario `norix-mcp` (crate `rmcp`). |
| `mcp/README.md` | Documentación | Configuración en clientes de IA. Guía: [mcp.md](./user/mcp.md). |
| `mcp/src/main.rs` | Entrada | Arranca el servidor MCP por stdio. |
| `mcp/src/server.rs` | Herramientas MCP | `deploy`, `status`, `logs`, `rollback`, `scale`. |
| `mcp/src/client.rs` | Cliente HTTP | Connect JSON contra `/api` con PAT. |
| `mcp/src/config.rs` | Configuración | `NORIX_API`/`NORIX_URL` y `NORIX_TOKEN` (o el token guardado por la CLI). |

### 3.7 `control-plane/` (servidor Go)

Ver también [control-plane/README.md](../control-plane/README.md).

#### Archivos de primer nivel y `cmd/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `control-plane/go.mod`, `go.sum` | Módulo Go | `github.com/D2LE2/norix/control-plane` y dependencias. |
| `control-plane/.env.example` | Plantilla | `DATABASE_URL`, `MIGRATION_DATABASE_URL`, `HTTP_ADDR`, `NORIX_BUILD_SECRETS_KEY`… |
| `control-plane/.dockerignore` | Exclusiones | Contexto de build Docker. |
| `control-plane/Dockerfile` | Imagen de desarrollo | Compila la web y el servidor; la usa `deploy/norix/docker-compose.yml`. |
| `control-plane/Dockerfile.prod` | Imagen de producción | UI embebida, CLI de Docker y cliente de PostgreSQL (backups); la usa `docker-compose.prod.yml`. |
| `control-plane/README.md` | Documentación | Responsabilidades, ejecución local, subcomandos, notas de seguridad. |
| `control-plane/cmd/server/main.go` | Binario principal | Lee los DSN, migra con el rol owner, abre `appPool` y `systemPool`, exige la clave de secretos, cifra env heredadas, siembra el join token, arranca la elección de líder y sus bucles, monta rutas (`newHandler`), TLS/mTLS opcional y apagado ordenado. Contiene `runLeaderCleanup`. |
| `control-plane/cmd/server/lifecycle.go` | Subcomandos | `check`, `update` (descarga y verifica `SHA256SUMS`) y `uninstall` para instalaciones bare. |
| `control-plane/cmd/server/main_test.go` | Test | Pruebas del handler raíz. |
| `control-plane/cmd/demo-deploy/main.go` | Utilidad | Crea proyecto y workloads de demostración directamente con `internal/db` y los despliega. |
| `control-plane/cmd/smoke-s7/main.go` | Smoke | Despliega nginx, comprueba HTTP y lo borra, contra una base de datos real (sprint S7). |

#### Paquetes de `control-plane/internal/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `internal/api/` | Capa de transporte | Handlers Connect RPC y HTTP, autenticación, RBAC, CORS, rate limit. Detalle abajo. |
| `internal/db/` | Capa de datos | Todo el SQL, migraciones embebidas, `WithTenant`, auditoría, scheduler con estado. Detalle abajo. |
| `internal/gen/` | Código generado | `v1/*.pb.go`, `*_grpc.pb.go` y `v1/paasv1connect/*.connect.go`. **No editar a mano.** |
| `internal/apptemplates/` | Catálogo de apps | `loader.go` carga plantillas YAML embebidas (`templates/`: gitea, n8n, postgres, rabbitmq, umami, uptime-kuma, vaultwarden) para el catálogo de un clic. |
| `internal/auth/` | Primitivas de auth | `password.go` (Argon2id), `token.go` (tokens aleatorios y su hash), `session.go` (`SessionIdentity`). |
| `internal/autoscaler/` | Autoscaler | `policy.go` calcula réplicas deseadas por CPU/RPS/memoria; `loop.go` lo ejecuta en el líder si `NORIX_AUTOSCALER=1`. |
| `internal/chaos/` | Catálogo de chaos | `scenarios.go` enumera los escenarios de fallo usados en los runbooks. |
| `internal/composeparse/` | Parser Compose | Analiza un `docker-compose.yml` en servicios editables y puertos. |
| `internal/desiredwatch/` | Pub/sub en memoria | `hub.go`: despierta los long-poll `WatchDesired` por nodo o a todos. |
| `internal/gitssrf/` | Anti-SSRF | Valida URLs Git (esquemas permitidos, rangos privados bloqueados). |
| `internal/ha/` | Alta disponibilidad | `lease.go` (lease en Postgres) y `elector.go` (`RunElection`): solo el líder ejecuta bucles de fondo. |
| `internal/limits/` | Límites duros | Máximos de nodos, proyectos, workloads y réplicas (`NORIX_MAX_*`). |
| `internal/localruntime/` | Runtime embebido | Reconcilia en el propio CP cuando `NORIX_EMBEDDED_RUNTIME=1`: `loop.go` (bucle), `docker.go` (Docker/nerdctl), `build.go` y `railpack.go` (builds), `edge.go` (Caddy), `network.go` (malla), `wasm.go`, `embedded.go` (activación). |
| `internal/microvm/` | Micro-VM (Experimental) | Validación de `BootSpec` y elección de hipervisor. |
| `internal/network/` | Red | `wireguard.go` (claves, direcciones, hosts DNS), `nftables.go` (valida las direcciones de los límites de salida), `certs.go` y `certs_dns01.go` (certificados de plataforma: DNS-01 con lego o autofirmados). |
| `internal/notify/` | Notificaciones | `deliver.go` (Slack, Discord, webhook, email, reintentos), `github_comment.go` (comentario de preview en la PR). |
| `internal/ops/` | Operaciones de fondo | `alerts.go` (`ops.Start`: nodos caídos, deploys fallidos, entrega de notificaciones, webhook de alertas), `sandboxes.go` (GC de sandboxes). |
| `internal/samlauth/` | SAML 2.0 | Metadata del IdP (`metadata.go`), Service Provider y claims (`sp.go`); `testdata/` con metadata de ejemplo. |
| `internal/scheduler/` | Scheduler puro | `scheduler.go` (`Select`: spread/binpack, roles, zonas, KVM). Sin base de datos. |
| `internal/secrets/` | Cifrado | `aes.go` (AES-GCM con `NORIX_BUILD_SECRETS_KEY`), `require.go` (arranque *fail-closed* sin clave). |
| `internal/shellhub/` | Web shell | `hub.go` empareja WebSocket del navegador y del agente; `features.go` (flags `NORIX_WEB_SHELL`, etc.). |
| `internal/statuspage/` | Página de estado | `GET /status` y `/api/status` en JSON. |
| `internal/telemetry/` | Telemetría | Heartbeat anónimo opcional (`NORIX_TELEMETRY=1` + URL). |
| `internal/version/` | Versión | `Current()`: `NORIX_VERSION` → ldflags → archivo `VERSION` embebido. |
| `internal/wasm/` | Wasm (Experimental) | Límites (`limits.go`) y `wasmtime serve` para el runtime embebido (`wasi_http.go`). |
| `internal/webui/` | SPA embebida | `embed.go` sirve `dist/` (copiado por `make embed-web`; los `assets/*` versionados son el último build). |

#### `internal/api/` agrupado por dominio

| Dominio | Archivos | Qué hacen |
|---|---|---|
| Infraestructura transversal | `middleware.go`, `session_context.go`, `node_context.go`, `rbac.go`, `errors.go`, `rate_limit.go`, `cors.go`, `client_cert.go`, `quota_guard.go` | Interceptor de autenticación (sesión, PAT o nodo), identidad en contexto, `requireSession`/`requireMutator`, traducción de errores a códigos Connect, rate limit de login y mutaciones, CORS, huella del certificado de cliente y mTLS obligatorio, cuotas por proyecto. |
| Auth y SSO | `auth.go`, `bootstrap_guard.go`, `oidc.go`, `saml.go` | `AuthService`, guardia de bootstrap seguro, handlers HTTP de OIDC y SAML. |
| Proyectos y workloads | `projects.go`, `workloads.go`, `environments.go`, `app_templates.go` | `ProjectService`, `WorkloadService` (CRUD, deploy, logs, releases, rollback, volúmenes, dominios), entornos, catálogo de apps. |
| Compose | `compose.go`, `compose_stacks.go` | Análisis Compose desde Git y stacks Compose aplicados como unidad. |
| Builds y webhooks | `hooks.go`, `github_preview_webhook.go` | Webhook de push de GitHub → build; token de webhook por workload; webhook de PR → preview. |
| Nodos y agente | `agent.go`, `agent_desired.go` | `AgentService` (enrolamiento, heartbeat, `WatchDesired`, reportes, cordon/drain, tokens, mTLS, egress) y armado/huella del snapshot deseado. |
| Variables | `project_variables.go`, `workload_variables.go` | Variables compartidas de proyecto, entorno y aplicación, y referencias desde workloads ([ADR-007](./adr/ADR-007-scoped-variable-stores.md)). |
| Equipos, cuotas, TOTP, SSO | `team.go` | `TeamService`. |
| Bases de datos | `database.go` | `DatabaseService`. |
| Sandboxes | `sandbox.go` | `SandboxService`. |
| Wasm | `wasm.go` | `WasmService` (Experimental). |
| Previews | `preview.go` | `PreviewService`. |
| Observabilidad y ops | `metrics.go`, `prometheus.go`, `logs_ingest.go`, `ops_http.go`, `export_http.go`, `notifications.go` | `MetricsService`, `GET /metrics`, ingesta de logs, backups/restore HTTP, exportación de auditoría y uso, canales de notificación. |
| Tareas programadas | `jobs.go` (y `internal/db/jobs.go`, `cron.go`) | `JobService`. El líder crea las ejecuciones cada 5 s (`runJobs` en `main.go`); la clave única `(job_id, scheduled_at)` evita duplicados. |
| Web shell | `shell.go`, `shell_ws.go` | WebSockets `/api/shell/ws` (navegador) y `/api/agent/shell-ws` (agente). |

Los 44 archivos `*_test.go` de `api/` y `db/` incluyen pruebas unitarias y pruebas de integración que usan Postgres real (`NORIX_TEST_DATABASE_URL`, `NORIX_TEST_APP_DATABASE_URL`).

#### `internal/db/` agrupado por dominio

| Dominio | Archivos | Qué hacen |
|---|---|---|
| Base | `database.go`, `tenant.go`, `audit.go`, `audit_record.go`, `audit_export.go` | `Open` (pool pgx), `Migrate` (golang-migrate con migraciones embebidas), `WithTenant`, auditoría y su exportación. |
| Auth | `auth.go`, `pat.go`, `totp.go`, `oidc_state.go`, `sso.go` | Usuarios, owner inicial, sesiones, PAT, TOTP, estado OIDC, proveedores SSO. |
| Workloads | `projects.go`, `workloads.go`, `deploy.go`, `schedule.go`, `scale_counts.go`, `preferred_port.go`, `releases.go`, `probes.go`, `volumes.go`, `env_crypto.go`, `environments.go` | Proyectos, workloads y borrado en dos fases, deploy, estado deseado/observado, scheduling y reubicación, límites, puertos, releases/rollback, probes, volúmenes, cifrado/revelado de env, entornos. |
| Builds | `builds.go` | Builds, logs, builds deseados por nodo, `ApplyObservedBuild`, tokens de webhook, registro. |
| Compose | `compose.go`, `compose_stacks.go`, `compose_stack_access.go` | Inventario de stacks, variables cifradas y volúmenes de stacks. |
| Nodos y agente | `nodes.go`, `node_credentials.go`, `node_delete.go`, `bootstrap_join.go`, `local_nodes.go` | Join tokens, enrolamiento, heartbeat, nodos caídos, credenciales (rotación, mTLS), borrado, join token de arranque, nodo local del runtime embebido. |
| Dominios y edge | `domains.go` | Rutas de dominio, plan de edge, snapshots, `ApplyObservedEdge`. |
| Red | `network.go` | Plan de malla WireGuard/nftables y políticas de egress. |
| Sandboxes | `sandboxes.go`, `sandbox_pool.go`, `sandbox_ttl.go` | Sandboxes, *warm pool*, caducidad. |
| Wasm | `wasm.go` | Funciones Wasm y plan deseado. |
| Previews | `previews.go`, `preview_workload.go`, `preview_url.go` | Previews por PR, su workload y su URL. |
| Ops y backups | `ops.go`, `managed_backup.go`, `observability.go`, `log_retention.go`, `notifications.go`, `autoscaler.go`, `usage.go` | Backups/restore de Postgres (local y S3), métricas y logs, retención, canales y cola de notificaciones, datos del autoscaler, registros de uso. |
| Bases de datos gestionadas | `managed_databases.go`, `managed_db_provision.go` | CRUD y aprovisionamiento. |
| Equipos, cuotas, variables | `teams.go`, `quotas.go`, `variable_stores.go`, `variable_entries_org.go`, `variable_entries_team.go`, `variable_entries_project.go`, `variable_entries_scoped.go`, `variable_entries_resolve.go`, `workload_variable_refs.go` | Equipos y miembros, cuotas, almacenes de variables por ámbito y su resolución al desplegar. |

**Migraciones** (`internal/db/migrations/`): 46 pares numerados `NNNNNN_nombre.up.sql` / `NNNNNN_nombre.down.sql` (de `000001_create_auth` a `000046_totp_last_step`). Se embeben en el binario (`//go:embed`) y se aplican al arrancar con el DSN owner (`MIGRATION_DATABASE_URL`), o solas con `-migrate-only`. Para un cambio de esquema, añade el siguiente número con su `down`. Las políticas RLS usan `current_setting('app.current_tenant_id')`.

### 3.8 `web/` (panel)

Ver también [web/README.md](../web/README.md).

#### Configuración

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `web/package.json`, `bun.lock` | Dependencias, con Bun | Scripts `dev`, `build` (`tsc -b && vite build`), `lint` (oxlint), `test:e2e`; dependencias (React 19, Connect, Radix, Tailwind 4, xterm). |
| `web/vite.config.ts` | Vite | Plugins, alias `@`, proxy de desarrollo a `:8080`, salida `dist/`. |
| `web/tsconfig.json`, `tsconfig.app.json`, `tsconfig.node.json` | TypeScript | Config de la app y de los archivos de Node (Vite). |
| `web/.oxlintrc.json` | Linter | Reglas oxlint (React, TS). |
| `web/components.json` | shadcn/ui | Config del generador de componentes. |
| `web/playwright.config.ts` | Playwright | E2E contra `NORIX_E2E_BASE_URL` (por defecto `:8080`). |
| `web/index.html` | HTML raíz | Monta `src/main.tsx`. |
| `web/.env.example` | Plantilla | `VITE_NORIX_API_URL`. |
| `web/.gitignore` | Git | Ignora `dist`, `node_modules`, resultados de tests. |
| `web/public/favicon.svg`, `icons.svg` | Estáticos | Favicon e iconos. |
| `web/README.md` | Documentación | Sistema de diseño y desarrollo. |

#### `web/src/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `src/main.tsx` | Arranque | Monta `App` con `LocaleProvider`, `TooltipProvider` y `Toaster`. |
| `src/App.tsx` | Raíz | Consulta el estado de bootstrap y muestra `BootstrapForm`, `LoginForm` o las rutas autenticadas. |
| `src/App.css`, `src/index.css` | Estilos | Estilos globales y tokens Tailwind. |
| `src/app/routes.tsx` | Rutas | `AuthenticatedRoutes`: `/overview`, `/projects`, `/nodes`, `/domains`, `/network`, `/observability`, `/databases`, `/sandboxes`, `/previews`, `/wasm`, `/ops`, `/teams`, `/settings/notifications`, `/app-templates` y sus detalles. |
| `src/api/clients.ts` | Clientes Connect | Un cliente por servicio sobre un transporte con Bearer. |
| `src/auth-client.ts` | Reexportación | Reexporta `authClient` (compatibilidad). |
| `src/gen/v1/*_pb.ts` | Código generado | Tipos y descriptores de servicio desde `proto/v1`. **No editar.** |
| `src/shared/i18n/` | Internacionalización | `LocaleContext.tsx`, `index.ts`, `messages.ts` (textos en inglés y carga del otro idioma), `es.ts` (textos en español), `modules/` (los de cada parte) y su test. |
| `src/shared/lib/` | Utilidades | `edge.ts` (URLs del edge), `format.ts` (formato), `status.ts` (estados). |
| `src/shared/ui/` | Componentes de dominio compartidos | `FormSelect.tsx`, `LogViewer.tsx`, `ResourceEmpty.tsx`, `status-badge.ts`. |
| `src/components/ui/` | Primitivas shadcn/ui | `alert`, `alert-dialog`, `avatar`, `badge`, `breadcrumb`, `button`, `card`, `command`, `dialog`, `dropdown-menu`, `empty`, `field`, `input`, `input-group`, `label`, `select`, `separator`, `sheet`, `sidebar`, `skeleton`, `sonner`, `table`, `tabs`, `textarea`, `tooltip`. Sin lógica de negocio. |
| `src/hooks/use-mobile.ts` | Hook | Detecta pantalla móvil (lo usa `sidebar.tsx`). |
| `src/lib/utils.ts` | Utilidad | `cn()` para combinar clases. |
| `src/assets/` | Imágenes | `hero.png`, `react.svg`, `vite.svg`: restos de la plantilla de Vite; ningún archivo de `src/` los importa. |

#### `web/src/features/` (una carpeta por funcionalidad)

Cada feature sigue el patrón `components/` (páginas y paneles), `services/` (llamadas a los clientes Connect) y, a veces, `lib/` (lógica pura con tests).

| Carpeta | Qué contiene |
|---|---|
| `features/auth/` | `BootstrapForm`, `LoginForm` (incluye SSO y TOTP), `auth-api.ts`, `session.ts` (`sessionStore`). |
| `features/dashboard/` | Esqueleto del panel: `DashboardShell`, `AppSidebar`, `CommandPalette`, `NavProgress`, `OverviewPage`, `SharedVariablesUsageCard`, series de métricas de agentes. |
| `features/projects/` | `ProjectsPage`, `ProjectDetailPage`, `ApplicationDetailPage` (workload), editores de env y volúmenes, entornos, stacks Compose, notificaciones, variables compartidas, pasos del deploy, inferencia de la fuente de deploy, parser de `.env`. |
| `features/apptemplates/` | `AppTemplatesPage`: catálogo de apps de un clic. |
| `features/nodes/` | `NodesPage`, `NodeDetailPage`, tarjeta de recursos, `NodeShellPanel` (web shell con xterm). |
| `features/domains/` | `DomainsPage`, `DomainDetailPage` (fase TLS), helpers de presentación. |
| `features/network/` | `NetworkPage` (salida a internet de cada app y conexión entre nodos) y `LimitForm`. |
| `features/observability/` | `ObservabilityPage`: métricas y logs. |
| `features/databases/` | `DatabasesPage`, `DatabaseDetailPage`. |
| `features/sandboxes/` | `SandboxesPage`, `SandboxDetailPage`. |
| `features/previews/` | `PreviewsPage`, `PreviewDetailPage`. |
| `features/wasm/` | `WasmPage` (Experimental). |
| `features/ops/` | `OpsPage` (backups, alertas, exportaciones), `BackupDetailPage`; `ops-api.ts` usa los endpoints HTTP `/api/ops/*`. |
| `features/teams/` | `TeamsPage`, `TeamDetailPage`, variables compartidas de organización y equipo. |
| `features/settings/` | `NotificationsSettingsPage`. |

#### `web/e2e/` y `web/design/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `web/e2e/helpers.ts` | Utilidades | Login y helpers para las specs. |
| `web/e2e/smoke.spec.ts` | E2E | `/healthz`, bootstrap, login y creación de un proyecto. |
| `web/e2e/lifecycle.spec.ts` | E2E | Por API y por UI: proyecto → workload de imagen → dominio → logs → borrado. |
| `web/design/stitch/*.html`, `README.md` | Referencias de diseño | Pantallas exportadas de Stitch (overview, nodos, dominios/ops, bases de datos, sandboxes, previews, wasm, observabilidad). Solo referencia visual; no se compilan. |

### 3.9 `deploy/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `deploy/norix/docker-compose.yml` | Stack de laboratorio | Postgres, control plane (Dockerfile de desarrollo), registro (zot), Pebble y Caddy. |
| `deploy/norix/docker-compose.prod.yml` | Stack de producción | Postgres + control plane + agente + proxy (perfil `edge`); lo usa `get-norix.sh --mode docker`. |
| `deploy/norix/docker-compose.hosted.yml`, `Caddyfile.hosted` | Override opcional | Modo alojado (#677): sin agente en el servidor del panel; el proxy solo sirve el panel. |
| `deploy/norix/docker-compose.embedded-runtime.yml` | Override opcional | Monta `docker.sock` en el CP y activa `NORIX_EMBEDDED_RUNTIME`. Mayor riesgo. |
| `deploy/norix/docker-compose.panel-tls.yml` | Override | URL pública y proxies de confianza cuando el panel tiene dominio. |
| `deploy/norix/docker-compose.patroni.yml` | Stack HA | etcd + 2 Patroni + HAProxy. |
| `deploy/norix/Caddyfile.bootstrap` | Caddyfile | Config inicial del Caddy de edge: abre la admin API en `:2019` y responde "norix edge ready" en `:80` hasta que el agente carga las rutas. |
| `deploy/norix/env.production.example` | Plantilla | Variables del stack de producción. |
| `deploy/norix/postgres-init/001-create-app-role.sh` | Init de Postgres | Crea o actualiza el rol `norix_app` (NOINHERIT) en el primer arranque. |
| `deploy/norix/zot-config.json` | Config | Registro de imágenes zot del laboratorio. |
| `deploy/postgresql/docker-compose.yml`, `.env.example` | Postgres suelto | Postgres para desarrollo. |
| `deploy/postgresql/patroni/` | Imagen Patroni | `Dockerfile`, `entrypoint.sh`, `patroni-template.yml`, `haproxy.cfg`, `docker-compose.yml`, `README.md`. |
| `deploy/caddy-pebble/docker-compose.yml` | Laboratorio edge | Caddy + Pebble para probar ACME en local. |
| `deploy/systemd/norix-agent.service` | Unidad systemd | Servicio del agente. |
| `deploy/systemd/norix-control-plane.service` | Unidad systemd | CP (variante con Docker). |
| `deploy/systemd/norix-control-plane.bare.service` | Unidad systemd | CP en modo bare. |

### 3.10 `scripts/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `scripts/get-norix.sh` | Instalador de un comando | `--mode docker` o `bare`, `--panel-domain`, `--acme-email`, `--supervise`. |
| `scripts/install.sh` | Herramienta de instalación | Subcomandos `up`, `preflight`, `upgrade`, `uninstall`, `checksums`, `verify-release`, `status`. |
| `scripts/install-agent.sh` | Instalador del agente | Descarga y verifica (SHA256 + cosign), o compila con `--from-source`; systemd o nohup. |
| `scripts/uninstall-agent.sh` | Desinstalador | Quita el agente; `--purge-workloads` opcional. |
| `scripts/uninstall-norix.sh` | Desinstalador | Quita el control plane (bare o Compose). |
| `scripts/backup-postgres.sh`, `restore-postgres.sh` | Backups | Volcado y restauración de la base de datos. |
| `scripts/dev-up.sh`, `dev-down.sh` | Laboratorio local | Levanta/para Postgres, Pebble, Caddy y registro (no el CP ni la web). |
| `scripts/ci-upgrade-smoke.sh` | CI | Arranca la última release publicada, crea datos con su API, arranca la versión actual y comprueba sesión, contraseña, aplicación y variables (#313). |
| `scripts/measure-footprint.sh` | Medición | Tamaño de binarios y RSS en reposo. |
| `scripts/sbom.sh` | SBOM | Genera SBOM (syft/CycloneDX). |
| `test/smoke/install-domains.sh` | Smoke (CI) | Instala Norix y abre el panel y una app en sus dominios por HTTPS (#518). |
| `test/smoke/browser.sh` | Smoke (CI) | Pruebas de Playwright con un control plane, su web y un agent reales (#314). |
| `test/smoke/installers.sh` | Smoke | Comprueba los instaladores sin red: checksums, firmas, `agent.env` y actualización. |
| `scripts/microvm/fetch.sh` | Micro-VM | Descarga y comprueba Cloud Hypervisor y su kernel, en versiones fijas (#461). |
| `test/microvm/measure.py` | Micro-VM | Mide versiones del hipervisor: arranque, copias de la memoria y compatibilidad (#461). |
| `scripts/microvm/fetch-firecracker-kernel.sh` | Micro-VM | Descarga `vmlinux` para Firecracker. |
| `scripts/microvm/oci-to-rootfs.sh` | Micro-VM | Convierte una imagen OCI en rootfs ext4. |

### 3.11 `test/` (pruebas de sistema)

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `test/lib/rpc.sh` | Librería | Helpers Connect JSON (curl + jq) para los smokes. |
| `test/multinode/` | E2E multinodo | `docker-compose.yml` (Postgres + CP + 3 agentes), `Dockerfile.cp`, `Dockerfile.agent`, `smoke.sh` (réplicas, cordon/drain, nodo caído), `.env.example`, `README.md`. |
| `test/chaos/` | Chaos | `agent-crash.sh`, `control-plane-restart.sh`, `db-restart.sh`, `network-partition.sh`, `run-all.sh`, `lib.sh`, `README.md`. |
| `test/load/` | Carga k6 | `k6-smoke.js`, `k6-api.js`, `lib/connect.js`, `mock-healthz.py` (servidor falso para CI), `README.md`. |
| `test/mesh/` | Malla | `connectivity.sh` (contrato de conectividad sin WireGuard real), `README.md`. |
| `test/microvm/` | Micro-VM | `smoke.sh` (Cloud Hypervisor) y `smoke-firecracker.sh`. |
| `test/patroni/` | HA Postgres | `failover.sh` y `README.md`. |

### 3.12 `terraform-provider-norix/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `main.go` | Entrada | Arranca el provider. |
| `internal/provider/provider.go` | Provider | Configuración (endpoint, PAT). |
| `internal/provider/project_resource.go`, `workload_resource.go`, `domain_resource.go`, `node_resource.go`, `join_token_resource.go` | Recursos | CRUD de cada recurso. |
| `internal/provider/nodes_data_source.go` | Data source | Lista de nodos. |
| `internal/client/client.go`, `types.go` | Cliente | Connect JSON a `/api/v1.<Servicio>/<Método>` con Bearer. |
| `*_test.go` | Tests | Unitarios y de aceptación. |
| `examples/basic/main.tf` | Ejemplo | Uso básico. |
| `Makefile`, `go.mod`, `go.sum`, `.gitignore`, `README.md` | Soporte | Build e instalación local, módulo y documentación. |

### 3.13 `sdk/` (Experimental)

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `sdk/go/norix.go`, `go.mod`, `README.md` | SDK Go | Cliente mínimo Connect JSON. |
| `sdk/python/src/norix/__init__.py`, `pyproject.toml`, `README.md` | SDK Python | Cliente mínimo. |
| `sdk/typescript/src/index.ts`, `package.json`, `README.md` | SDK TS | Cliente mínimo (proyectos, workloads, sandboxes, logs). |

### 3.14 `examples/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `examples/README.md` | Índice | Qué prueba cada ejemplo. |
| `examples/hello-go/` | Go con Dockerfile | `main.go`, `go.mod`, `Dockerfile`, `README.md`: build por Dockerfile. |
| `examples/hello-go-railpack/` | Go sin Dockerfile | `main.go`, `go.mod`: build por Railpack. |
| `examples/hello-node/` | Node sin Dockerfile | `server.js`, `package.json`. |
| `examples/hello-python/` | Python sin Dockerfile | `app.py`, `requirements.txt`, `Procfile`. |
| `examples/hello-static/` | Sitio estático | `index.html`. |
| `examples/compose-multi-service/` | Compose | `docker-compose.yml` con `api/` (Node) y `web/` (nginx), `README.md`. |

### 3.15 `images/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `images/README.md` | Guía | Cómo obtener kernel y rootfs de micro-VM. |
| `images/.gitignore` | Git | Evita versionar `vmlinux` y rootfs. |

### 3.16 `docs/`

| Ruta | Qué es | Para qué sirve |
|---|---|---|
| `docs/README.md` | Mapa de la documentación | Por dónde empezar según el público. |
| `docs/ESTRUCTURA_Y_ARQUITECTURA.md` | Este documento | Mapa de carpetas y flujos. |
| `docs/ARQUITECTURA_Y_BUENAS_PRACTICAS.md` | Guía de arquitectura | Reglas por capa (web, Go, Rust), RLS, contratos, pruebas. |
| `docs/ESTADO_Y_PLAN_V1.md` | Estado | Estado frente al plan S0–S22. |
| `docs/AUTH_OIDC_TOTP.md` | Auth | Configuración de TOTP y OIDC. |
| `docs/AGENT_PRODUCTION_CHECKLIST.md` | Checklist | Agente en producción. |
| `docs/UPGRADE.md` (y `.es.md`), `docs/UPDATE_AND_UNINSTALL.md` | Operación | Actualizar y desinstalar. |
| `docs/threat-model-s19.md` | Seguridad | Modelo de amenazas STRIDE. |
| `docs/adr/` | ADR | ADR-001 (stack) a ADR-007 (variables); ADR-009–011 sandboxes (Proposed, epic #338); ADR-008 reservado Functions (#356). |
| `docs/runbooks/` | Runbooks | Instalación bare, 3 nodos, permisos de migración, failover de Postgres (EN/ES), operaciones S7. |
| `docs/user/` | Guía de usuario | Una página por funcionalidad; `docs/user/es/` tiene la versión en español. |
| `docs/proposals/SELFHOST_INSTALL.md` | Propuesta | Instalador self-host (ya implementado como `get-norix.sh`). |
| `docs/archive/` | Archivo | Cierres de sprint y plan original. No se mantiene. |
| `docs/images/dashboard-preview.svg` | Imagen | Captura usada en el README. |

---

## 4. Contratos y generación de código

```text
proto/v1/*.proto
   │  buf lint      (buf.yaml)
   │  buf generate  (buf.gen.yaml)
   ├──► control-plane/internal/gen/v1/*.pb.go, *_grpc.pb.go
   │    control-plane/internal/gen/v1/paasv1connect/*.connect.go   ← handlers Go
   └──► web/src/gen/v1/*_pb.ts                                      ← clientes TS

Rust (agent, cli, mcp): sin generación; structs serde escritos a mano
que siguen los nombres JSON de los mensajes protobuf.
```

- **Go.** Cada servicio implementa la interfaz `paasv1connect.<Servicio>Handler`, y `main.go` la registra con `Register<Servicio>Handler`.
- **TypeScript.** `web/src/api/clients.ts` hace `createClient(<Servicio>, transport)` con los descriptores generados.
- **Rust.** Si añades o renombras un campo usado por el agente, actualiza también el struct de `agent/src/client.rs` (y de la CLI/MCP si aplica). Los campos en JSON van en `camelCase`.
- **Reglas.** No edites código generado. Añade campos nuevos sin reutilizar números. Comprueba `buf breaking`.

Objetivos del `Makefile`:

| Objetivo | Qué hace |
|---|---|
| `make proto` | `proto-lint` + `proto-generate`. |
| `make proto-lint` | `buf lint`. |
| `make proto-generate` | `buf generate` y `git diff --exit-code proto/`. |
| `make web` | `bun install --frozen-lockfile && bun run build` en `web/`. |
| `make embed-web` | Copia `web/dist` a `control-plane/internal/webui/dist`. |
| `make control-plane` | Copia `VERSION`, compila `bin/norix-control-plane` con la versión en ldflags. |
| `make agent` | `cargo build --release` del agente. |
| `make build` | `embed-web` + `control-plane` + `agent`. |
| `make test` | `go test ./...`, build de la web y `cargo test` del agente. |
| `make clean` | Borra binarios y `dist`, y deja un `index.html` de relleno en `webui/dist`. |

---

## 5. Configuración

Las listas completas están en los `.env.example` y READMEs de cada componente. Aquí van las más importantes y dónde se leen.

### Control plane

| Variable | Dónde se lee | Para qué |
|---|---|---|
| `DATABASE_URL` | `cmd/server/main.go` | DSN del rol de aplicación `norix_app` (`appPool`). |
| `MIGRATION_DATABASE_URL` | `cmd/server/main.go` | DSN del rol owner: migraciones, backups y `systemPool`, que cambia a `norix_system` al conectar. Si falta, se usa `DATABASE_URL`. |
| `HTTP_ADDR` | `cmd/server/main.go` | Dirección de escucha (por defecto `:8080`). |
| `NORIX_TLS_CERT`, `NORIX_TLS_KEY` | `cmd/server/main.go` | HTTPS directo en el CP. |
| `NORIX_AGENT_MTLS_CA`, `NORIX_REQUIRE_AGENT_MTLS` | `internal/api/client_cert.go` | mTLS de agentes (opcional u obligatorio). |
| `NORIX_BUILD_SECRETS_KEY` | `internal/secrets` | Clave AES (64 hex). Sin ella el CP no arranca, salvo `NORIX_ALLOW_INSECURE_DEV_SECRETS=1`. |
| `NORIX_ALLOW_INSECURE_BOOTSTRAP` | `internal/api/bootstrap_guard.go` | Permite crear el primer admin por HTTP no local. |
| `NORIX_PUBLIC_URL`, `NORIX_WEB_ORIGIN`, `CORS_ALLOWED_ORIGINS` | `internal/api/cors.go`, `oidc.go` | Origen público, CORS y redirecciones OIDC. |
| `NORIX_BOOTSTRAP_JOIN_TOKEN` | `internal/db/bootstrap_join.go` | Join token sembrado para el agente de Compose. |
| `NORIX_CADDY_ADMIN_URL`, `NORIX_EDGE_UPSTREAM_HOST`, `NORIX_ACME_CA` | `internal/db/domains.go` | Plan de edge. |
| `NORIX_ACME_EMAIL`, `NORIX_ACME_DNS_PROVIDER`, `NORIX_PLATFORM_HOSTNAME` | `internal/network/certs*.go` | Certificados de plataforma (DNS-01). |
| `NORIX_REGISTRY` | `internal/db/builds.go` | Registro al que se publican las imágenes construidas. |
| `NORIX_NODE_STALE_SECS` | `internal/db/nodes.go` | Cuándo un nodo pasa a offline. |
| `NORIX_DELETE_ORPHAN_AFTER` | `internal/db/workloads_delete.go` | Cuánto espera un borrado a un nodo offline antes de mostrarse `orphaned` (5m). |
| `NORIX_APPLY_WIREGUARD` | `internal/db/network.go` | Aplicar la malla (por defecto sí) o solo escribir configs. |
| `NORIX_EMBEDDED_RUNTIME` | `internal/localruntime/embedded.go` | Reconciliar contenedores desde el CP. |
| `NORIX_AUTOSCALER`, `NORIX_AUTOSCALER_*` | `internal/autoscaler/loop.go` | Activar y ajustar el autoscaler. |
| `NORIX_MAX_*` | `internal/limits/limits.go` | Límites duros. |
| `NORIX_GITHUB_WEBHOOK_SECRET`, `NORIX_GITHUB_TOKEN` | `internal/api/github_preview_webhook.go`, `internal/notify/github_comment.go` | Previews de PR. |
| `NORIX_BACKUP_DIR`, `NORIX_BACKUP_S3_*` | `internal/db/ops.go`, `managed_backup.go` | Backups del control plane, y copia en S3 de los de las bases de datos (los ficheros locales están en el agent, `agent/src/managed_db_ops.rs`). |
| `NORIX_ALERT_WEBHOOK_URL`, `NORIX_SMTP_*` | `internal/ops/alerts.go`, `internal/notify/deliver.go` | Alertas y email. |
| `NORIX_LOG_RETENTION_DAYS`, `NORIX_LOG_RETENTION_BYTES` | `internal/db/log_retention.go` | Retención de logs. |
| `NORIX_WEB_SHELL`, `NORIX_NODE_HOST_SHELL`, `NORIX_SHELL_AUDIT_IO` | `internal/shellhub/features.go` | Web shell. |
| `NORIX_SAML_SP_KEY_PEM`, `NORIX_SAML_SP_CERT_PEM` | `internal/samlauth/sp.go` | Clave del Service Provider SAML. |
| `NORIX_TELEMETRY`, `NORIX_TELEMETRY_URL` | `internal/telemetry` | Telemetría opcional. |
| `NORIX_VERSION` | `internal/version` | Forzar la versión reportada. |

### Agente

Se leen en `agent/src/config.rs` salvo que se indique. Tabla completa en [agent/README.md](../agent/README.md).

| Variable | Para qué |
|---|---|
| `NORIX_CONTROL_PLANE_URL` | URL base del CP (se le añade `/api`). |
| `NORIX_JOIN_TOKEN` | Join token para el primer enrolamiento. |
| `NORIX_NODE_NAME`, `NORIX_AGENT_WORKDIR` | Nombre del nodo y directorio de estado (`node-state.json`). |
| `NORIX_HEARTBEAT_SECS`, `NORIX_WATCH_DESIRED`, `NORIX_WATCH_TIMEOUT_SECS` | Heartbeat y long-poll. |
| `NORIX_AGENT_CLIENT_CERT`, `NORIX_AGENT_CLIENT_KEY`, `NORIX_AGENT_CA_CERT` | mTLS (`client.rs`). |
| `NORIX_BUILD_CONCURRENCY`, `NORIX_BUILD_TIMEOUT_SECS`, `NORIX_BUILDKIT_*` | Builds (`build.rs`). |
| `NORIX_GIT_SSRF_ALLOWLIST` | Excepciones anti-SSRF (`gitssrf.rs`). |
| `NORIX_COMPOSE_BIND_ALLOWLIST`, `NORIX_COMPOSE_ALLOW_HOST_ACCESS`, `NORIX_COMPOSE_UP_TIMEOUT_SECS` | Stacks Compose. |
| `NORIX_MANAGED_DB_BIND` | IP donde escuchan las bases de datos gestionadas nuevas (`127.0.0.1`). |
| `NORIX_EDGE_STATE_DIR` | Estado del edge. |
| `NORIX_WASM_SERVE` | Desactivar `wasmtime serve`. |
| `NORIX_NODE_HOST_SHELL` | Shell del host (`shell.rs`). |
| `NORIX_MICROVM_*`, `NORIX_FIRECRACKER*`, `NORIX_CLOUD_HYPERVISOR` | Micro-VM (`microvm.rs`, Experimental). |
| `NORIX_AGENT_LOG_LEVEL` | Filtro de `tracing` (`main.rs`). |

### Web, CLI y MCP

| Componente | Variable | Dónde |
|---|---|---|
| Web | `VITE_NORIX_API_URL` | `web/src/api/clients.ts` (por defecto `/api`), `ops-api.ts`, `teams-api.ts`, `LoginForm.tsx`. |
| Web (E2E) | `NORIX_E2E_BASE_URL`, `NORIX_E2E` | `web/playwright.config.ts`, `package.json`. |
| CLI | `NORIX_API`, `NORIX_TOKEN` | `cli/src/main.rs`. |
| MCP | `NORIX_API` (o `NORIX_URL`), `NORIX_TOKEN` | `mcp/src/config.rs`. |

---

## 6. Cómo moverse por el código

| Si quieres cambiar… | Mira… |
|---|---|
| Un RPC nuevo o un campo de la API | `proto/v1/<servicio>.proto` → `make proto` → handler en `control-plane/internal/api/` → servicio en `web/src/features/<feature>/services/`. Si lo usa el agente, `agent/src/client.rs`. |
| Una consulta SQL o una tabla | `control-plane/internal/db/<dominio>.go` y una migración nueva en `internal/db/migrations/` (`up` y `down`). Usa `WithTenant` en la transacción. |
| Quién puede hacer qué (roles) | `internal/api/rbac.go` y las llamadas a `requireMutator` en cada handler. |
| Login, sesiones, PAT, procedimientos públicos | `internal/api/auth.go`, `middleware.go`, `session_context.go`, `internal/auth/`, `internal/db/auth.go`, `pat.go`. |
| Dónde se colocan las réplicas | `internal/scheduler/scheduler.go` (lógica pura) e `internal/db/schedule.go` (`PickScheduledNode`, `DeployWorkloadReplicas`, `RescheduleOrphanReplicas`). |
| Lo que el agente recibe como estado deseado | `internal/api/agent_desired.go` (`loadDesiredSnapshot`, `fingerprintDesired`) y `internal/db/deploy.go` (`ListDesiredWorkloadsForNode`). |
| Cómo el agente arranca o para contenedores | `agent/src/runtime.rs` (`decide_reconcile`, `build_run_argv`, `reconcile_rolling`). |
| El build desde Git | `internal/db/builds.go` (CP) y `agent/src/build.rs` (agente). |
| El borrado de workloads | `internal/db/workloads.go` (`DeleteWorkload`, `PurgeDeletingWorkloads`) y `runLeaderCleanup` en `cmd/server/main.go`. |
| Dominios, Caddy, TLS | `internal/db/domains.go`, `agent/src/edge.rs`, `deploy/norix/Caddyfile.*`, `internal/network/certs.go`. |
| La malla WireGuard / nftables | `internal/network/`, `internal/db/network.go`, `agent/src/network.rs`. |
| Una página o un menú del panel | `web/src/app/routes.tsx`, `web/src/features/dashboard/AppSidebar.tsx` y la carpeta de la feature. Textos en `web/src/shared/i18n/messages.ts` (inglés) y `es.ts` (español). |
| Un componente visual base | `web/src/components/ui/` (shadcn) o `web/src/shared/ui/`. |
| Un endpoint HTTP que no es Connect | `newHandler` en `control-plane/cmd/server/main.go` y el handler en `internal/api/` (`hooks.go`, `ops_http.go`, `oidc.go`, `saml.go`…). |
| Un trabajo periódico | `internal/ops/alerts.go`, `internal/autoscaler/loop.go` o `runLeaderCleanup`; todos se lanzan en el callback de `ha.RunElection`. |
| El instalador o la desinstalación | `scripts/get-norix.sh`, `scripts/install.sh`, `scripts/install-agent.sh`, `cmd/server/lifecycle.go`, `agent/src/update.rs`. |
| Un comando de la CLI o una herramienta MCP | `cli/src/main.rs` o `mcp/src/server.rs`. |

---

## 7. Documentos relacionados

- [Mapa de la documentación](./README.md)
- [Arquitectura y buenas prácticas](./ARQUITECTURA_Y_BUENAS_PRACTICAS.md)
- [README](../README.md) · [README en español](../README.es.md)
- [Guía de contribución](../CONTRIBUTING.es.md) · [English](../CONTRIBUTING.md)
- [Visión y madurez](../VISION.md) · [Estado y plan v1](./ESTADO_Y_PLAN_V1.md) · [ISSUES.md](../ISSUES.md)
- ADR: [001 stack](./adr/ADR-001-stack.md) · [002 Postgres](./adr/ADR-002-postgres-only-v1.md) · [003 secretos de build](./adr/ADR-003-build-secrets.md) · [004 auth del agente](./adr/ADR-004-agent-auth.md) · [005 CLI en Rust](./adr/ADR-005-rust-cli.md) · [006 web shell](./adr/ADR-006-node-web-shell.md) · [007 almacenes de variables](./adr/ADR-007-scoped-variable-stores.md) · [009 sandboxes alcance](./adr/ADR-009-sandboxes-scope-and-releases.md) · [010 aislamiento](./adr/ADR-010-sandbox-isolation-tiers.md) · [011 canal/guest/snapshots](./adr/ADR-011-sandbox-control-plane-guest-snapshots.md)
- READMEs de componentes: [control-plane](../control-plane/README.md) · [agent](../agent/README.md) · [cli](../cli/README.md) · [mcp](../mcp/README.md) · [web](../web/README.md) · [terraform](../terraform-provider-norix/README.md) · [examples](../examples/README.md)
- Runbooks: [instalación bare](./runbooks/BARE_INSTALL.md) · [3 nodos](./runbooks/BETA1_3NODE_INSTALL.md) · [permisos de migración y RLS](./runbooks/MIGRATION_PERMISSIONS.md) · [operaciones S7](./runbooks/S7_OPERATIONS.md) · [failover de Postgres](./runbooks/POSTGRES_HA_FAILOVER.es.md)
- [Auth OIDC/TOTP](./AUTH_OIDC_TOTP.md) · [Modelo de amenazas](./threat-model-s19.md) · [Seguridad](../SECURITY.md)
- [Guía de usuario](./user/README.md) · [en español](./user/es/README.md)
