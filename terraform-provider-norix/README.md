# terraform-provider-norix

Terraform provider for the Norix control plane ([#57](https://github.com/D2LE2/norix/issues/57)).

Talks Connect JSON + PAT (`norix_pat_…`), same contract as the Rust CLI and MCP server.

## Resources

| Resource | API |
|---|---|
| `norix_project` | CreateProject / ListProjects / DeleteProject |
| `norix_workload` | Create / Update / Deploy / DeployFromGit / Delete / ListWorkloads |
| `norix_domain` | AssignDomain / UnassignDomain / ListDomains |
| `norix_join_token` | CreateJoinToken (agent enroll) |
| `norix_node` | UpdateNodeSchedule / CordonNode / DeleteNode (a node that is already connected) |
| `norix_database` | Create / List / Delete, SetManagedDatabaseBackups, RevealManagedDatabaseUri |
| `norix_shared_variable` | List / Upsert / Delete of the variables of the organization, a team, a project or an environment |
| `norix_sandbox_template` / `norix_sandbox_pool` / `norix_sandbox_policy` | What lives longer than a sandbox (Beta): its templates, the ones that wait, and the rules |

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

The settings of each one are in [`docs/`](docs/index.md), written from the code: after a change of a schema or of `examples/`, run `make docs` (it needs `terraform`). CI fails when they are old.

## Known limits

- The provider cannot set volumes, health checks or the update strategy. An update keeps the ones set in the panel.
- It has no resource for the catalog of services: a `norix_workload` with the image of the service does the same.
- The state has the values of `env_vars` and of the variables, and the addresses of the databases, in clear text. Encrypt it, and never save it in Git.

## Tests

```bash
make test          # httptest unit tests
# With a panel that has a node:
NORIX_API=http://127.0.0.1:8080 NORIX_TOKEN=norix_pat_… make testacc
```

In CI, the job *Managed databases smoke* starts a panel with a node and runs `make testacc` against it.

## Registry

Not published yet. What is ready: the docs, the manifest, and the files of a version, which `make release VERSION=1.0.0` leaves in `dist/` (Linux, macOS and Windows, with their checksums and the version inside).

What a maintainer has to do, once ([how the Registry works](https://developer.hashicorp.com/terraform/registry/providers/publishing)):

1. Create the public repository `terraform-provider-norix` with the content of this directory. The Registry reads nothing else.
2. Create a GPG key (RSA or DSA), and add its public part to the Registry.
3. For each version: `make release VERSION=X.Y.Z`, sign the checksums with `gpg --detach-sign terraform-provider-norix_X.Y.Z_SHA256SUMS`, and upload the zips, the manifest, the checksums and the `.sig` to a GitHub release with the tag `vX.Y.Z`.
4. Sign in to the Registry with GitHub and publish the provider. After that, it reads each new release alone.
