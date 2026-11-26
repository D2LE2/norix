# Guía de usuario de Norix

Documentación oficial para quien **usa la plataforma** (dashboard), no para instalar el control plane.

| | |
|---|---|
| **Instalar Norix** (operadores) | [`README.es.md`](../../../README.es.md) · [`BARE_INSTALL`](../../runbooks/BARE_INSTALL.md) |
| **Usar el dashboard** | Empieza en [Primeros pasos](./getting-started.md) |
| **English (canónico)** | [`../README.md`](../README.md) |
| **Actualizar / desinstalar** | [`UPDATE_AND_UNINSTALL.md`](../../UPDATE_AND_UNINSTALL.md) |
| **Postgres HA (Patroni)** | [`POSTGRES_HA_FAILOVER.es.md`](../../runbooks/POSTGRES_HA_FAILOVER.es.md) (#52) |

## Contenido

1. [Primeros pasos](./getting-started.md)
2. [Mapa del dashboard](./dashboard.md)
3. [Proyectos y workloads](./projects-workloads.md)
3b. [Entornos y variables compartidas](./environments-variables.md)
3c. [Almacenes de variables](./variable-stores.md)
3d. [Plantillas de apps](./app-templates.md)
4. [Desplegar](./deploying.md)
4a. [Stacks Compose](./compose-stacks.md) — el compose entero como una unidad con `docker compose`
4b. [Historial de releases y rollback](./releases-rollback.md) — snapshots inmutables, restore en un clic
4c. [Updates rolling](./rolling-updates.md) — start-before-stop, maxSurge / maxUnavailable
4d. [Probes](./probes.md) — liveness / readiness HTTP·TCP·exec
4e. [Volúmenes persistentes](./volumes.md) — montajes Docker, nodo sticky, backup/delete
5. [Nodos y agents](./nodes-agents.md)
5a. [Reconcile más rápido](./faster-reconcile.md) — long-poll WatchDesired vs heartbeat (#44)
5b. [Socket Docker](./docker-socket.md) — quién monta `docker.sock`, proxy/rootless
5c. [Autenticación del agent](./agent-auth.md) — rotar/revocar token, mTLS opcional
5d. [CLI (`norix`)](./cli.md) — CLI en Rust: deploy, logs, nodes, rollback
5e. [Servidor MCP](./mcp.md) — clientes AI (Cursor / Claude): deploy, status, logs, rollback, scale (#53)
5f. [Proveedor Terraform](./terraform.md) — proyectos, workloads, dominios, nodos (#57)
5g. [Shell web](./web-shell.md) — terminales interactivos en el host del nodo y en workloads (owner/admin)
6. [Dominios y TLS](./domains.md)
7. [TLS en producción](./production-tls.md) — dominio → DNS → certificados → panel HTTPS y apps
8. [Bases de datos](./databases.md)
9. [Red y edge](./network.md)
9b. [Entornos preview](./previews.md) — PR → URL única (#21)
10. [Ops y backups](./ops.md)
10b. [Límites de escala](./scale-limits.md) — topes configurables (#45)
10b2. [Autoscaler](./autoscaler.md) — HPA CPU/mem/RPS + UI (#49)
10b3. [Runtime Wasm](./wasm.md) — OCI → Wasmtime + edge (#47)
10c. [Huella de recursos](./footprint.md) — tamaño / RSS (#43)
10d. [Pruebas de caos](./chaos.md) — crash agent, restart CP/DB, partición (#41)
10e. [Sandboxes](./sandboxes.md) — entornos aislados y efímeros para comandos puntuales
10f. [Aislamiento con micro-VM](./microvm-isolation.md) — runtime Cloud Hypervisor (experimental)
11. [Acceso y equipos](./access.md)
12. [Solución de problemas](./troubleshooting.md)
13. [Pruebas de carga (k6)](./load-tests.md) — smoke + escenarios API

## Qué es Norix

Plano de control PaaS **autoalojado**. Desde la UI creas proyectos, despliegas desde imagen o Git, unes workers con agents, dominios con TLS, bases de datos y operaciones (backups).

Estado beta: [`ESTADO_Y_PLAN_V1.md`](../../ESTADO_Y_PLAN_V1.md). Versión actual del CP: badge bajo el logo **N** o `GET /status`.
