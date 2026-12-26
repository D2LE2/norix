# App templates

Ready-made applications that you deploy with one click. Each one is a normal application of a project: you can change it, give it a domain or delete it.

## Catalog

| Template | Image | You write | Good to know |
|---|---|---|---|
| Gitea | `gitea/gitea:1.22` | — | Installer on the first visit. Data in `/data` |
| n8n | `n8nio/n8n:1` | — | Data in `/home/node/.n8n` |
| PostgreSQL 16 | `postgres:16-alpine` | Password | [Databases](./databases.md) also gives you backups and keeps the port private |
| RabbitMQ | `rabbitmq:3-management-alpine` | Password | Panel on 15672. AMQP (5672) is only for the applications of the same project |
| Umami | `ghcr.io/umami-software/umami:postgresql-v2.15.1` | `DATABASE_URL` | Create the PostgreSQL first. The first user is `admin` / `umami`: change it |
| Uptime Kuma | `louislam/uptime-kuma:1` | — | Data in `/app/data` |
| Vaultwarden | `vaultwarden/server:1.32.5` | — | Needs HTTPS: add a domain. Data in `/data` |

For Redis, use [Databases](./databases.md): it has a password and a private port.

## Deploy

1. Open **Services** in the menu.
2. Choose the **project** and the **environment**.
3. Press **Deploy** and fill in the form. Norix makes the internal keys of n8n and Umami if you leave them empty.
4. The page of the application opens. Without a server online, it waits for one.

> - The port of an application is open to anyone who can reach the server. Finish the setup of Gitea or Uptime Kuma right after you deploy: until then, anyone can do it.
> - The data of each template is in a [volume](./volumes.md), so it stays when you change the application. RabbitMQ does not have one: its queues are lost when the container is replaced.

## API

- `ProjectService.ListAppTemplates`: the catalog. `required` says which variables need a value.
- `ProjectService.DeployAppTemplate`: creates and deploys the application. It answers `InvalidArgument` if a required value is missing.

## Add a template

One file in `control-plane/internal/apptemplates/templates/`:

| Field | Meaning |
|---|---|
| `id`, `name`, `category`, `description`, `notes` | What the catalog shows |
| `image`, `container_port`, `cpu_shares`, `memory_limit_mb`, `default_workload_name` | The application |
| `volumes[]`: `name`, `path` | Folders that keep their data |
| `readiness` | How Norix checks that it answers: `http` (default) or `tcp`, for programs that are not a website |
| `env[]`: `key`, `value`, `description` | Variables |
| `env[].secret` | Hidden, and in the form |
| `env[].required` | The application is not deployed without it. Use it for every password |
| `env[].generate` | Norix makes a random value if it is empty |

The image must start without extra arguments. Check that every template starts:

```bash
cd control-plane && NORIX_TEST_TEMPLATES=1 go test ./internal/apptemplates -run TestEveryTemplateStarts -v -timeout 40m
```
