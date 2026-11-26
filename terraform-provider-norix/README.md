# terraform-provider-norix

Terraform provider for the Norix control plane ([#57](https://github.com/D2LE2/norix/issues/57)).

Talks Connect JSON + PAT (`norix_pat_…`), same contract as the Rust CLI and MCP server.

## Resources

| Resource | API |
|---|---|
| `norix_project` | CreateProject / ListProjects / DeleteProject |
| `norix_workload` | Create / Update / Delete / ListWorkloads |
| `norix_domain` | AssignDomain / UnassignDomain / ListDomains |
| `norix_join_token` | CreateJoinToken (agent enroll) |
| `norix_node` | UpdateNodeSchedule / RevokeNodeToken (import enrolled node) |

Data source: `data.norix_nodes` → ListNodes.

## Local install

```bash
cd terraform-provider-norix
make install
```

`~/.terraformrc` (optional override while developing):

```hcl
provider_installation {
  dev_overrides {
    "D2LE2/norix" = "/absolute/path/to/terraform-provider-norix/bin"
  }
  direct {}
}
```

## Example

```hcl
provider "norix" {
  endpoint = "http://127.0.0.1:8080"
  # token from NORIX_TOKEN preferred
}

resource "norix_project" "demo" {
  name = "tf-demo"
}

resource "norix_workload" "web" {
  project_id      = norix_project.demo.id
  name            = "web"
  image_or_source = "nginx:alpine"
  source_kind     = "image"
}

resource "norix_domain" "local" {
  project_id  = norix_project.demo.id
  workload_id = norix_workload.web.id
  hostname    = "tf-demo.localhost"
  tls_mode    = "internal"
}
```

## Known limits

- Creating or updating a `norix_workload` only stores the workload definition. The provider does not call `Deploy` or `DeployFromGit` yet, so nothing runs until you deploy from the dashboard, the CLI (`norix deploy`) or the API ([#334](https://github.com/D2LE2/norix/issues/334)).

## Tests

```bash
make test          # httptest unit tests
# with CP + PAT:
TF_ACC=1 NORIX_API=http://127.0.0.1:8080 NORIX_TOKEN=norix_pat_… make testacc
```

## Registry publication

HashiCorp Terraform Registry typically expects a **dedicated** public repo `terraform-provider-norix`, signed releases `vX.Y.Z`, and a GPG key. This monorepo ships the source + `make install` / `dev_overrides` path; publish from a split repo when ready (same pattern as typed SDKs leaving Norix core).
