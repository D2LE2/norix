# App templates

Ready-made apps that you deploy with one click. Each one is a normal app of a project: you can change it, give it a domain or delete it.

## Catalog

All of them start on amd64 and on arm64: CI tries it every night.

| Template | Image | You write | Database | Memory limit | Good to know |
|---|---|---|---|---|---|
| Actual Budget | `actualbudget/actual-server:26.12.0-alpine` | — | — | 512 MB | Add a domain with HTTPS before you use it. The first time you open it, you choose a password. |
| changedetection.io | `ghcr.io/dgtlmoon/changedetection.io:0.71.5` | — | — | 512 MB | It has no password at the start. Set one in its settings as soon as you open it. |
| Directus | `directus/directus:12.8.0` | Password | PostgreSQL | 768 MB | Enter with admin@example.com and your password. Then change the email in your profile. |
| Flowise | `flowiseai/flowise:3.1.4` | — | PostgreSQL | 1536 MB | The first time you open it, you create your account. |
| FreshRSS | `freshrss/freshrss:1.31.1-alpine` | — | — | 256 MB | The first time you open it, you finish the installation on its page. Choose SQLite: it needs nothing else. |
| Ghost | `ghost:6.85.2-alpine` | — | MySQL | 512 MB | Add a domain, write it in the variable url with https, and deploy again. Then create your account at /ghost. |
| Gitea | `gitea/gitea:29.0.0` | — | — | 1024 MB | Installer on the first visit |
| Grafana | `grafana/grafana:13.4.1` | Password | — | 512 MB | The user is admin. |
| Jellyfin | `jellyfin/jellyfin:12.4` | — | — | 2048 MB | The first time you open it, you finish the installation on its page. Your films go in the folder /media. |
| linkding | `sissbruecker/linkding:1.47.0-alpine` | Password | — | 512 MB | The user is admin. |
| Mealie | `ghcr.io/mealie-recipes/mealie:v3.33.0` | — | — | 1024 MB | The first user is changeme@example.com with the password MyPassword. Change both as soon as you enter. |
| Meilisearch | `getmeili/meilisearch:v1.60.2` | — | — | 1024 MB | Your apps need its key, MEILI_MASTER_KEY. It is in the variables of this app. |
| Memos | `neosmemo/memos:26.11.3` | — | — | 256 MB | The first account is the administrator. Create it as soon as it runs. |
| Metabase | `metabase/metabase:v0.66.4.3` | — | PostgreSQL | 1536 MB | The first start takes one or two minutes. Then you create your account. |
| n8n | `n8nio/n8n:3.8.4` | — | — | 1024 MB |  |
| Nextcloud | `nextcloud:35.0.4-apache` | — | PostgreSQL | 1024 MB | Add your domain before you open it: it only answers at the address that you use the first time. Then you create your account. |
| NocoDB | `nocodb/nocodb:2026.12.2` | — | — | 1536 MB | The first account is the administrator. Create it as soon as it runs. |
| PostgreSQL 16 (image) | `postgres:16-alpine` | Password | — | 1024 MB | [Databases](./databases.md) also gives you backups and keeps the port private |
| Qdrant | `qdrant/qdrant:v1.21.0` | — | — | 1024 MB | Its page is at /dashboard. Your apps need its key, QDRANT__SERVICE__API_KEY. It is in the variables of this app. |
| RabbitMQ | `rabbitmq:4.4.2-management-alpine` | Password | — | 512 MB | Panel on 15672. AMQP (5672) is only for the apps of the same project |
| Stirling PDF | `stirlingtools/stirling-pdf:3.6.3` | Password | — | 2048 MB | The user is admin. |
| Umami | `ghcr.io/umami-software/umami:3.5.1` | — | PostgreSQL | 512 MB | The first user is `admin` / `umami`: change it |
| Uptime Kuma | `louislam/uptime-kuma:2.5.14` | — | — | 512 MB |  |
| Vaultwarden | `vaultwarden/server:1.38.0` | — | — | 512 MB | Needs HTTPS: add a domain |
| WordPress | `wordpress:7.2.0-php8.4-apache` | — | MariaDB | 512 MB | Add your domain before you open it: WordPress saves the address that you use the first time. Then you finish the installation on its page. |

If a template has a **database**, Norix creates it too, on the same server and with daily backups. It is called like the app, with `-db` at the end. When you delete the app, the database stays.

### What comes back from a backup

Every night, a test of Norix writes something in each service with its own page or API, backs it up, deletes its volumes and its database, restores them, and reads it again (#798).

- **What comes back:** everything in its [volumes](./volumes.md#backups) and in its [database](./databases.md#backups). Restore both, with the app stopped, and start it after. Nobody should use the app between the backup of its database and the one of its files: they are two backups.
- **The variables of the app stay in Norix**, and some services cannot read their data without them: the key of n8n or Metabase, for example. If you make the app again in another place, copy them too.
- **What does not come back:** the queues of RabbitMQ, which has no volume, and what you put in a container outside of its volumes.
- **What the test checks as a file, and not with the service:** the films of Jellyfin and its cache, the extensions of FreshRSS and the files of Flowise. Those services have no way to write there without a browser or other files.

The catalog is short on purpose: each template starts in the tests of Norix with that version. The names and brands belong to their projects. For other apps, use an [image or a Compose file](./compose-stacks.md).

For Redis, use [Databases](./databases.md): it has a password and a private port.

## Deploy

1. Open **Services** in the menu.
2. Choose the **project** and the **environment**.
3. Choose the app, fill in the form and press **Deploy**. Norix makes the internal keys and the database of the apps that need them.
4. The page of the app opens. Norix needs a connected node: without one, the form tells you.

> - The port of an app is open to anyone who can reach the server. Finish the setup of the apps where the first visit creates the account right after you deploy: until then, anyone can do it.
> - The data of each template is in a [volume](./volumes.md), so it stays when you change the app. RabbitMQ does not have one: its queues are lost when the container is replaced.

## API

- `ProjectService.ListAppTemplates`: the catalog. `required` says which variables need a value.
- `ProjectService.DeployAppTemplate`: creates and deploys the app. It answers `InvalidArgument` if a required value is missing.

## Add a template

One file in `control-plane/internal/apptemplates/templates/`:

| Field | Meaning |
|---|---|
| `id`, `name`, `category`, `description`, `notes` | What the catalog shows |
| `image`, `container_port`, `cpu_shares`, `memory_limit_mb`, `default_workload_name` | The app |
| `database` | `postgres`, `mysql` or `mariadb`: Norix creates one, and the variables read it with `{db.url}`, `{db.host}`, `{db.port}`, `{db.user}`, `{db.password}` and `{db.name}` |
| `volumes[]`: `name`, `path` | Folders that keep their data |
| `readiness` | How Norix checks that it answers: `http` (default) or `tcp`, for programs that are not a website |
| `env[]`: `key`, `value`, `description` | Variables |
| `env[].secret` | Hidden, and in the form |
| `env[].required` | The app is not deployed without it. Use it for every password |
| `env[].generate` | Norix makes a random value if it is empty |

The image must start without extra arguments. Check that every template starts:

```bash
cd control-plane && NORIX_TEST_TEMPLATES=1 go test ./internal/apptemplates -run TestEveryTemplateStarts -v -timeout 40m
```

Say also how to write and read its data, in `backup_services_test.go`: without it, CI fails. Then check that it comes back from a backup:

```bash
SERVICES=ghost test/smoke/catalog-backups.sh
```
