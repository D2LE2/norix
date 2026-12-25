# Terraform provider

Manage Norix projects, workloads, domains, and nodes with Terraform ([#57](https://github.com/D2LE2/norix/issues/57)).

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
| `norix_workload` | Image or git; update replicas/image |
| `norix_domain` | Assign hostname; needs `project_id` for Read |
| `norix_join_token` | Agent enroll token (sensitive) |
| `norix_node` | Schedule (`role`/`zone`) + revoke on destroy; import enrolled id |

Data: `data.norix_nodes`.

## Known limits

- Updating a `norix_workload` replaces its whole definition. Settings that the provider does not have, such as volumes, health checks or the update strategy, go back to their defaults. Change those apps in the dashboard.
- Creating or updating a `norix_workload` only stores the workload definition. The provider does not call `Deploy` or `DeployFromGit` yet, so nothing runs until you deploy from the dashboard, the CLI (`norix deploy`) or the API ([#334](https://github.com/D2LE2/norix/issues/334)).

## Acceptance tests

```bash
TF_ACC=1 NORIX_API=http://127.0.0.1:8080 NORIX_TOKEN=norix_pat_… \
  go test ./internal/provider -run TestAcc -count=1 -timeout 20m -v
```

(from `terraform-provider-norix/`)

## Registry

Publishing to the HashiCorp Registry needs a dedicated `terraform-provider-norix` GitHub repo, tagged releases, and GPG signing. Until then use `make install` / `dev_overrides`.
