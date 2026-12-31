# Proveedor Terraform

Gestiona proyectos, apps, dominios y nodos de Norix con Terraform ([#57](https://github.com/D2LE2/norix/issues/57)).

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
| `norix_workload` | Imagen o Git, con sus [variables](#variables). Crear y actualizar también despliegan, y esperan a que la app funcione (30 minutos como máximo) |
| `norix_domain` | Asigna hostname; necesita `project_id` para Read |
| `norix_join_token` | Clave para añadir un nodo |
| `norix_node` | Rol, zona, etiquetas y pausa (`cordoned`) de un nodo conectado. Lo que no escribes se queda como está. Destruirlo quita el nodo de Norix |
| `norix_database` | PostgreSQL, MySQL, MariaDB o Redis, con sus copias. Espera hasta que acepta conexiones. Mira [Bases de datos](#bases-de-datos) |
| `norix_shared_variable` | Una variable para varias apps: de la organización, un equipo, un proyecto o un entorno |
| `norix_sandbox_template` | Una versión de una plantilla para sandboxes (Beta). Mira [Sandboxes](#sandboxes) |
| `norix_sandbox_pool` | Sandboxes que esperan, ya arrancados (Beta) |
| `norix_sandbox_policy` | Qué pueden ser los sandboxes de la organización o de un proyecto (Beta). Necesita el token de un propietario |

Data: `data.norix_nodes`, `data.norix_sandbox_templates`.

Si un despliegue falla, `terraform apply` muestra el error de la app o de la compilación. Terraform marca la app que falla en su primer despliegue, y el siguiente `apply` la crea de nuevo.

Para crear una app hace falta un nodo conectado.

Todos los ajustes están en la [referencia](../../../terraform-provider-norix/docs/index.md) (en inglés), que se escribe a partir del código.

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

- `env_vars` es la lista completa. La que no está se borra, también si alguien la añadió en el panel.
- Sin `env_vars`, Terraform no toca las del panel. Si quitas `env_vars` de tu fichero, se quedan como están.
- El plan y los logs dicen `(sensitive value)`. **El estado guarda los valores en claro**: ponlo en un sitio que lo cifre y que pueda leer poca gente, y nunca en Git.
- Norix las guarda cifradas y no las devuelve, así que Terraform no ve si alguien cambió un valor en el panel.
- Después de importar una app, el primer `apply` envía otra vez todas sus variables.

## Bases de datos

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

- `connection_uri` es la dirección con su contraseña. Úsala en `env_vars` de una app del mismo entorno.
- **Otro nombre, motor, proyecto o entorno crea otra base de datos, vacía.** Con `prevent_destroy`, Terraform se para.
- Sin `backup_schedule` no hay copias automáticas.
- Al destruirla, su volumen y sus copias se quedan en el nodo.
- La app tiene que estar en el mismo nodo. Con varios nodos, usa **Conectar a una app** en el panel, que la mueve allí.

## Sandboxes

Terraform hace lo que vive más que un [sandbox](./sandboxes.md): las plantillas, los sandboxes que esperan y las reglas. Para los sandboxes en sí usa la CLI o un SDK. Hay un [ejemplo](../../../terraform-provider-norix/examples/sandboxes/main.tf) completo.

- **Cualquier cambio en una plantilla construye otra versión** y quita la de antes. Con `create_before_destroy` siempre hay una lista. La construcción es parte de `apply`: si falla, ves su salida y no cambia nada.
- Una reserva con el nombre de la plantilla siempre tiene su última versión.
- Las reglas también cuentan para las plantillas y las reservas de Terraform. Unas reglas que ningún nodo puede cumplir se guardan, y es un sandbox nuevo el que recibe el error.
- Después de importar una plantilla, Terraform no conoce su `isolation`, su `env` ni su `egress_allow`: si tu archivo los tiene, el siguiente `apply` la construye otra vez.

## Importar lo que ya tienes

```bash
terraform import norix_project.shop PROJECT_ID
terraform import norix_workload.web PROJECT_ID/WORKLOAD_ID
terraform import norix_domain.shop  PROJECT_ID/DOMAIN_ID
terraform import norix_node.madrid  NODE_ID
terraform import norix_database.main PROJECT_ID/DATABASE_ID
terraform import norix_shared_variable.sentry project/PROJECT_ID/SENTRY_DSN
terraform import norix_sandbox_template.tools PROJECT_ID/TEMPLATE_ID
terraform import norix_sandbox_pool.tools     PROJECT_ID/TEMPLATE/ISOLATION/CPU/MEMORY_MB/DISK_MB
terraform import norix_sandbox_policy.all     organization   # o PROJECT_ID
```

Un `norix_join_token` no se puede importar: Norix lo enseña una sola vez.

## Límites conocidos

- El provider no puede definir volúmenes, comprobaciones de salud ni la estrategia de actualización. Hazlo desde el panel: una actualización de Terraform los conserva.
- El catálogo de servicios no tiene recurso. Usa `norix_workload` con la imagen del servicio.

## Pruebas

Desde `terraform-provider-norix/`:

| Comando | Necesita un panel |
|---|---|
| `make test` | No |
| `make testacc` | Sí, con un nodo, `NORIX_API` y `NORIX_TOKEN`. Crea uno de cada recurso, los importa, los cambia y los borra |

Las dos corren en CI con cada cambio.

## Registry

El provider todavía no está en el Terraform Registry. `make release VERSION=1.0.0` deja en `dist/` los ficheros que necesita, sin firmar. El [README del provider](../../../terraform-provider-norix/README.md#registry) tiene los pasos. Mientras tanto, usa `make install`.
