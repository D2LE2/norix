# Guía de usuario de Norix

Documentación oficial para quien **usa Norix**, después de instalarlo. Está completa en español.

| | |
|---|---|
| **Instalar Norix** (operadores) | [`README.es.md`](../../../README.es.md) · [`BARE_INSTALL`](../../runbooks/BARE_INSTALL.es.md) |
| **Usar el dashboard** | Empieza en [Primeros pasos](./getting-started.md) |
| **English** | [`../README.md`](../README.md) |
| **Actualizar / desinstalar** | [`UPDATE_AND_UNINSTALL.es.md`](../../UPDATE_AND_UNINSTALL.es.md) |
| **Postgres HA (Patroni)** | [`POSTGRES_HA_FAILOVER.es.md`](../../runbooks/POSTGRES_HA_FAILOVER.es.md) (#52) |

## Contenido

0. [De un servidor vacío a tu primera app](./walkthrough.md): instalar, desplegar, HTTPS, volver atrás y borrar
1. [Primeros pasos](./getting-started.md)
2. [Panel](./dashboard.md)
3. [Proyectos y apps](./projects-workloads.md)
3b. [Entornos y variables compartidas](./environments-variables.md)
3c. [Almacenes de variables](./variable-stores.md)
3d. [Secretos de Vault o AWS](./external-secrets.md) — una variable dice dónde está el secreto (Beta)
3e. [Entrar en una nube sin claves guardadas](./workload-identity.md) — un token para cada app, para AWS, Google Cloud o Vault (Beta)
3f. [Modelos para los sandboxes](./sandbox-models.md) — sin su clave, con presupuestos (Beta)
3g. [Preguntar antes a una persona](./sandbox-approvals.md) — lo que un sandbox solo hace después de un sí (Beta)
3h. [Las trazas de un asistente](./agent-tracing.md) — qué hizo en su sandbox, en tu OpenTelemetry (Beta)
3i. [Grabaciones de un sandbox](./sandbox-recordings.md) — vuelve a ver lo que mostraron sus comandos (Beta)
3j. [Código de un repositorio](./sandbox-git.md) — un sandbox que empieza con él, y una pull request con lo que cambió (Beta)
3k. [El mismo trabajo muchas veces](./sandbox-batches.md) — un sandbox por elemento, y sus resultados (Beta)
3l. [Sandboxes que empiezan solos](./sandbox-triggers.md) — con un webhook firmado, una hora o una cola (Beta)
3m. [Un navegador y un escritorio](./sandbox-browser.md) — para Playwright y para asistentes, en un sandbox (Beta)
3n. [Servidores MCP en un sandbox](./hosted-mcp-servers.md) — herramientas de otras personas, separadas de tus datos (Beta)
3o. [Sandboxes en tus agentes](./agent-frameworks.md) — Claude Agent SDK, OpenAI Agents SDK y LangGraph (Beta)
3d. [Plantillas de apps](./app-templates.md)
3e. [Nuevo recurso: Norix y Coolify](./new-resource-vs-coolify.md)
4. [Desplegar](./deploying.md)
4f. [Repositorios Git privados](./deploy-keys.md)
4g. [Repositorios de GitHub, GitLab y Gitea](./git-providers.md)
4a. [Stacks Compose](./compose-stacks.md) — el compose entero como una unidad con `docker compose`
4b. [Historial de releases y volver a una versión](./releases-rollback.md) — snapshots inmutables, restore en un clic
4c. [Actualizaciones sin corte](./rolling-updates.md) — start-before-stop, maxSurge / maxUnavailable
4d. [Probes](./probes.md) — liveness / readiness HTTP·TCP·exec
4g. [Tareas programadas](./cron-jobs.md) — ejecutar una orden a una hora, con historial y reintentos
4h. [Apps que se apagan sin visitas](./idle-apps.md) — y se encienden con la siguiente
4e. [Volúmenes persistentes](./volumes.md) — montajes Docker, nodo sticky, copia/delete
5. [Nodos y agents](./nodes-agents.md)
5a. [Cambios más rápidos](./faster-reconcile.md) — long-poll WatchDesired vs aviso (#44)
5b. [Socket Docker](./docker-socket.md) — quién monta `docker.sock`, proxy/rootless
5b2. [Modo alojado](./hosted-mode.md) — el panel no ejecuta nada en su propio servidor (#677)
5c. [Autenticación del agent](./agent-auth.md) — rotar/revocar token, mTLS opcional
5d. [CLI (`norix`)](./cli.md) — CLI en Rust: desplegar, logs, nodes, volver a una versión
5e. [Asistentes de IA](./mcp.md) — conectar Claude Code u otro cliente MCP desde el panel (#603)
5f. [Proveedor Terraform](./terraform.md) — proyectos, apps, dominios, nodos (#57)
5g. [Shell web](./web-shell.md) — terminales interactivos en el host del nodo y en apps (owner/admin)
6. [Dominios y TLS](./domains.md)
7. [TLS en producción](./production-tls.md) — dominio → DNS → certificados → panel HTTPS y apps
8. [Bases de datos](./databases.md)
9. [Red y proxy](./network.md)
9b. [Entornos preview](./previews.md) — PR → URL única (#21)
10. [Ops y copias](./ops.md)
10a. [Logs y métricas fuera de Norix](./log-drains.md) — Loki, Datadog, syslog, OpenTelemetry (Beta)
10b. [Enviar la auditoría a otro sistema](./audit-export.md) — un SIEM o un bucket (Beta)
10b. [Límites de escala](./scale-limits.md) — topes configurables (#45)
10b2. [Autoscaler](./autoscaler.md) — HPA CPU/mem/RPS + UI (#49)
10b3. [Runtime Wasm](./wasm.md) — OCI → Wasmtime + edge (experimental)
10c. [Huella de recursos](./footprint.md) — tamaño / RSS (#43)
10d. [Pruebas de caos](./chaos.md) — crash agent, restart CP/DB, partición (#41)
10e. [Sandboxes](./sandboxes.md) — ejecuta código separado del resto, durante un rato (Beta), también [un asistente que escribe código](./sandbox-agent-demo.md) y [con el SDK de E2B](./e2b-compat.md) (Experimental)
10f. [Aislamiento con micro-VM](./microvm-isolation.md) — runtime Cloud Hypervisor (experimental)
11. [Acceso y equipos](./access.md)
12. [Solución de problemas](./troubleshooting.md)
13. [Pruebas de carga (k6)](./load-tests.md) — smoke + escenarios API

## Qué es Norix

Norix es una **plataforma para desplegar apps en tus propios servidores**. La instalas en tu VPS y desde el panel:

- creas **proyectos** y **apps**
- despliegas desde una **imagen** o un **repositorio Git**
- añades **dominios** con HTTPS
- usas **agents** en una o más máquinas, que ejecutan los contenedores
- gestionas **bases de datos**, **sandboxes**, **previews** y copias de seguridad

Qué es estable y qué no: [tabla de madurez](../../../VISION.md#3-honest-status-feature-maturity) (en inglés). Tu versión sale bajo el logo del panel y en `GET /status`.
