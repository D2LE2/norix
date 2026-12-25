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
| `norix_workload` | Imagen o Git. Crear y actualizar también despliegan, y esperan a que la app funcione (30 minutos como máximo) |
| `norix_domain` | Asigna hostname; necesita `project_id` para Read |
| `norix_join_token` | Token de enroll del agent |
| `norix_node` | Schedule + revoke; importar id ya enrollado |

Data: `data.norix_nodes`.

Si un despliegue falla, `terraform apply` muestra el error de la app o de la compilación. Terraform marca la app que falla en su primer despliegue, y el siguiente `apply` la crea de nuevo.

Para crear una app hace falta un nodo conectado.

## Límites conocidos

- El provider no puede definir variables, volúmenes, comprobaciones de salud ni la estrategia de actualización. Hazlo desde el dashboard: una actualización de Terraform los conserva.

## Tests de aceptación

```bash
TF_ACC=1 NORIX_API=http://127.0.0.1:8080 NORIX_TOKEN=norix_pat_… \
  go test ./internal/provider -run TestAcc -count=1 -timeout 20m -v
```

## Registry

La publicación en HashiCorp Registry suele requerir un repo dedicado, tags firmados y GPG. Mientras: `make install` / `dev_overrides`.
