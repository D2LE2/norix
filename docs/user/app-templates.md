# App templates

**App templates** are embedded YAML starters shipped with the control plane. The dashboard lists them and can deploy a **container workload** into a chosen project and environment.

## Catalog

| Template | Image | Notes |
|---|---|---|
| Redis 7 | `redis:7-alpine` | Optional `REDIS_PASSWORD`; for managed Redis use **Databases** |
| PostgreSQL 16 (image) | `postgres:16-alpine` | Image-only; prefer **Databases** for managed Postgres |
| Uptime Kuma | `louislam/uptime-kuma:1` | Monitoring UI on port 3001 |
| n8n | `n8nio/n8n:1` | Set `N8N_ENCRYPTION_KEY` for production; volume `/home/node/.n8n` |
| MinIO | `bitnami/minio:2024` | S3 API on 9000; set `MINIO_ROOT_PASSWORD` |
| RabbitMQ | `rabbitmq:3-management-alpine` | Management UI 15672; AMQP 5672 inside |
| Gitea | `gitea/gitea:1.22` | First-run installer; persist `/data` |
| Plausible Analytics | `plausible/analytics:v2.1.1` | Needs Postgres + ClickHouse URLs before it boots |
| Vaultwarden | `vaultwarden/server:1.32.5` | Persist `/data`; set `DOMAIN` + HTTPS |
| Umami | `ghcr.io/umami-software/umami:postgresql-v2.15.1` | Requires Postgres `DATABASE_URL` |

Further starters are welcome as good-first-issue PRs adding one YAML under `control-plane/internal/apptemplates/templates/`.

## Deploy from the UI

1. Open **App templates** (sidebar) or **Projects → Browse templates**
2. Select **project** and **environment**
3. Click **Deploy** on a card
4. Fill **secret** env vars when prompted (listed values are masked as `********` in the catalog API)
5. You are redirected to the new workload detail page; deploy runs automatically when an agent is enrolled

## API

`ProjectService.ListAppTemplates` — metadata with masked secrets.

`ProjectService.DeployAppTemplate` — creates a workload via the same DB path as **Create workload**, then calls **Deploy** when a pool/runtime is available.

## Template format (operators)

Templates live under `control-plane/internal/apptemplates/templates/*.yaml` and are loaded with `go:embed`. Fields: `id`, `name`, `category`, `description`, `image`, `container_port`, `cpu_shares`, `memory_limit_mb`, `default_workload_name`, `env[]` (`key`, `value`, `secret`, `description`), and optional `notes`.
