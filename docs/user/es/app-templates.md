# Plantillas de apps

Las **plantillas de apps** son YAML embebidos en el plano de control. El panel las lista y permite desplegar un **workload contenedor** en un proyecto y entorno.

## Catálogo

| Plantilla | Imagen | Notas |
|---|---|---|
| Redis 7 | `redis:7-alpine` | `REDIS_PASSWORD` opcional; para Redis gestionado usa **Bases de datos** |
| PostgreSQL 16 (imagen) | `postgres:16-alpine` | Solo imagen; mejor **Bases de datos** para Postgres gestionado |
| Uptime Kuma | `louislam/uptime-kuma:1` | UI de monitorización en el puerto 3001 |
| n8n | `n8nio/n8n:1` | Pon `N8N_ENCRYPTION_KEY` en producción; volumen `/home/node/.n8n` |
| MinIO | `bitnami/minio:2024` | API S3 en 9000; define `MINIO_ROOT_PASSWORD` |
| RabbitMQ | `rabbitmq:3-management-alpine` | UI gestión 15672; AMQP 5672 dentro |
| Gitea | `gitea/gitea:1.22` | Instalador en el primer acceso; persiste `/data` |
| Plausible Analytics | `plausible/analytics:v2.1.1` | Requiere URLs de Postgres + ClickHouse antes de arrancar |
| Vaultwarden | `vaultwarden/server:1.32.5` | Persiste `/data`; define `DOMAIN` + HTTPS |
| Umami | `ghcr.io/umami-software/umami:postgresql-v2.15.1` | Requiere `DATABASE_URL` de Postgres |

Más starters como good-first issues: un YAML en `control-plane/internal/apptemplates/templates/`.

## Desplegar desde la UI

1. Abre **Plantillas** en la barra lateral o **Proyectos → Ver plantillas**
2. Elige **proyecto** y **entorno**
3. Pulsa **Desplegar** en una tarjeta
4. Completa variables **secretas** si las pide (en la API van como `********`)
5. Redirige al detalle del workload; el deploy se encola si hay un agente enrollado

## API

`ProjectService.ListAppTemplates` — metadatos con secretos enmascarados.

`ProjectService.DeployAppTemplate` — crea el workload como **Create workload** y llama a **Deploy** cuando hay runtime.

## Formato (operadores)

Ficheros en `control-plane/internal/apptemplates/templates/*.yaml`, cargados con `go:embed`.
