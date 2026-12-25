# Proveedor Terraform

Gestiona proyectos, workloads, dominios y nodos de Norix con Terraform ([#57](https://github.com/D2LE2/norix/issues/57)).

Código: [`terraform-provider-norix/`](../../../terraform-provider-norix/). Auth: PAT (`norix_pat_…`), igual que la [CLI](./cli.md) y el [MCP](./mcp.md).

## Instalación local

```bash
cd terraform-provider-norix
make install
export NORIX_TOKEN=norix_pat_…
export NORIX_API=http://127.0.0.1:8080
```

## Provider

```hcl
provider "norix" {
  endpoint = "http://127.0.0.1:8080"
  token    = var.norix_token
}
```

## Recursos

| Tipo | Notas |
|---|---|
| `norix_project` | Create / delete; renombrar = replace |
| `norix_workload` | Imagen o git; update réplicas/imagen |
| `norix_domain` | Asigna hostname; necesita `project_id` para Read |
| `norix_join_token` | Token de enroll del agent |
| `norix_node` | Schedule + revoke; importar id ya enrollado |

Data: `data.norix_nodes`.

## Límites conocidos

- Actualizar un `norix_workload` reemplaza toda su definición. Los ajustes que el provider no tiene, como volúmenes, comprobaciones de salud o estrategia de actualización, vuelven a sus valores por defecto. Cambia esas apps desde el dashboard.
- Crear o actualizar un `norix_workload` solo guarda la definición del workload. El provider todavía no llama a `Deploy` ni a `DeployFromGit`, así que no se ejecuta nada hasta que despliegues desde el dashboard, la CLI (`norix deploy`) o la API ([#334](https://github.com/D2LE2/norix/issues/334)).

## Tests de aceptación

```bash
TF_ACC=1 NORIX_API=http://127.0.0.1:8080 NORIX_TOKEN=norix_pat_… \
  go test ./internal/provider -run TestAcc -count=1 -timeout 20m -v
```

## Registry

La publicación en HashiCorp Registry suele requerir un repo dedicado, tags firmados y GPG. Mientras: `make install` / `dev_overrides`.
