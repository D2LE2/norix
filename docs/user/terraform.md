# Terraform provider

Manage Norix projects, apps, domains, and nodes with Terraform ([#57](https://github.com/D2LE2/norix/issues/57)).

Source: [`terraform-provider-norix/`](../../terraform-provider-norix/). Auth: PAT (`norix_pat_…`) like the [CLI](./cli.md) and [MCP](./mcp.md).

## Install (local)

```bash
cd terraform-provider-norix
make install
export NORIX_TOKEN=norix_pat_…
export NORIX_API=http://127.0.0.1:8080
```

Optional `~/.terraformrc` `dev_overrides` while iterating — see provider README.

## Provider

```hcl
provider "norix" {
  endpoint = "http://127.0.0.1:8080" # or NORIX_API
  token    = var.norix_token         # or NORIX_TOKEN
}
```

## Resources

| Type | Notes |
|---|---|
| `norix_project` | Create / delete; rename = replace |
| `norix_workload` | Image or Git, with its [variables](#variables). Create and update also deploy, and wait until the app runs (30 minutes at most) |
| `norix_domain` | Assign hostname; needs `project_id` for Read |
| `norix_join_token` | Key to add a node (sensitive) |
| `norix_node` | Role, zone, labels and pause (`cordoned`) of a node that is connected. What you do not write stays as it is. Destroying it removes the node from Norix |
| `norix_database` | PostgreSQL, MySQL, MariaDB or Redis, with its backups. Waits until it accepts connections. See [Databases](#databases) |
| `norix_shared_variable` | A variable for several apps: of the organization, a team, a project or an environment |
| `norix_sandbox_template` | A version of a template for sandboxes (Beta). See [Sandboxes](#sandboxes) |
| `norix_sandbox_pool` | Sandboxes that wait, already started (Beta) |
| `norix_sandbox_policy` | What the sandboxes of the organization or of a project can be (Beta). It needs the token of an owner |

Data: `data.norix_nodes`, `data.norix_sandbox_templates`.

If a deploy fails, `terraform apply` shows the error of the app or of the build. Terraform marks an app that failed in its first deploy, and the next `apply` creates it again.

Creating an app needs a connected node.

Every setting is in the [reference](../../terraform-provider-norix/docs/index.md), which is written from the code.

## Variables

```hcl
resource "norix_workload" "web" {
  project_id      = norix_project.shop.id
  name            = "web"
  image_or_source = "nginx:1.29-alpine"

  env_vars = {
    LOG_LEVEL  = "info"
    STRIPE_KEY = var.stripe_key
  }
}
```

- `env_vars` is the complete list. One that is not there is removed, also if somebody added it in the panel.
- Without `env_vars`, Terraform does not touch the ones of the panel. If you delete `env_vars` from your file, they stay as they are.
- The plan and the logs say `(sensitive value)`. **The state keeps the values in clear text**: save it in a place that encrypts it and that few people can read, and never in Git.
- Norix keeps them encrypted and does not return them, so Terraform does not see that somebody changed a value in the panel.
- After you import an app, the first `apply` sends all its variables again.

## Databases

```hcl
resource "norix_database" "main" {
  project_id      = norix_project.shop.id
  name            = "main"
  engine          = "postgres"
  backup_schedule = "0 3 * * *"

  lifecycle {
    prevent_destroy = true
  }
}
```

- `connection_uri` is the address with its password. Use it in `env_vars` of an app of the same environment.
- **A new name, engine, project or environment makes another database, empty.** With `prevent_destroy`, Terraform stops instead.
- Without `backup_schedule` there are no automatic backups.
- When you destroy it, its volume and its backups stay on the node.
- The app has to be on the same node. With several nodes, use **Connect to an app** in the panel, which moves it there.

## Sandboxes

Terraform makes what lives longer than a [sandbox](./sandboxes.md): the templates, the sandboxes that wait, and the rules. For the sandboxes themselves use the CLI or an SDK. There is a complete [example](../../terraform-provider-norix/examples/sandboxes/main.tf).

- **Any change of a template builds another version** and removes the one of before. With `create_before_destroy`, there is always one that is ready. The build is part of `apply`: if it fails, you see its output and nothing changes.
- A pool with the name of the template always has its last version.
- The rules also count for the templates and the pools of Terraform. Rules that no node can keep are saved, and it is a new sandbox that gets the error.
- After you import a template, Terraform does not know its `isolation`, `env` or `egress_allow`: if your file has them, the next `apply` builds it again.

## Import what you already have

```bash
terraform import norix_project.shop PROJECT_ID
terraform import norix_workload.web PROJECT_ID/WORKLOAD_ID
terraform import norix_domain.shop  PROJECT_ID/DOMAIN_ID
terraform import norix_node.madrid  NODE_ID
terraform import norix_database.main PROJECT_ID/DATABASE_ID
terraform import norix_shared_variable.sentry project/PROJECT_ID/SENTRY_DSN
terraform import norix_sandbox_template.tools PROJECT_ID/TEMPLATE_ID
terraform import norix_sandbox_pool.tools     PROJECT_ID/TEMPLATE/ISOLATION/CPU/MEMORY_MB/DISK_MB
terraform import norix_sandbox_policy.all     organization   # or PROJECT_ID
```

A `norix_join_token` cannot be imported: Norix shows it only once.

## Known limits

- The provider cannot set volumes, health checks or the update strategy. Set them in the panel: an update from Terraform keeps them.
- The catalog of services has no resource. Use `norix_workload` with the image of the service.

## Tests

From `terraform-provider-norix/`:

| Command | Needs a panel |
|---|---|
| `make test` | No |
| `make testacc` | Yes, with a node, `NORIX_API` and `NORIX_TOKEN`. It creates one of each resource, imports and changes them, and deletes them |

Both run in CI on every change.

## Registry

The provider is not in the Terraform Registry yet. `make release VERSION=1.0.0` leaves in `dist/` the files that it needs, without a signature. The [README of the provider](../../terraform-provider-norix/README.md#registry) has the steps. Until then, use `make install`.
