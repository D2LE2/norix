# Plantillas de aplicaciones

Aplicaciones ya preparadas que despliegas con un clic. Cada una es una aplicación normal de un proyecto: puedes cambiarla, darle un dominio o borrarla.

## Catálogo

| Plantilla | Imagen | Escribes | Conviene saber |
|---|---|---|---|
| Gitea | `gitea/gitea:1.22` | — | Instalador en la primera visita. Datos en `/data` |
| n8n | `n8nio/n8n:1` | — | Datos en `/home/node/.n8n` |
| PostgreSQL 16 | `postgres:16-alpine` | Contraseña | [Bases de datos](./databases.md) además hace copias y mantiene privado el puerto |
| RabbitMQ | `rabbitmq:3-management-alpine` | Contraseña | Panel en el 15672. AMQP (5672) solo es para las aplicaciones del mismo proyecto |
| Umami | `ghcr.io/umami-software/umami:postgresql-v2.15.1` | `DATABASE_URL` | Crea antes el PostgreSQL. El primer usuario es `admin` / `umami`: cámbialo |
| Uptime Kuma | `louislam/uptime-kuma:1` | — | Datos en `/app/data` |
| Vaultwarden | `vaultwarden/server:1.32.5` | — | Necesita HTTPS: añade un dominio. Datos en `/data` |

Para Redis usa [Bases de datos](./databases.md): tiene contraseña y un puerto privado.

## Desplegar

1. Abre **Servicios** en el menú.
2. Elige el **proyecto** y el **entorno**.
3. Pulsa **Desplegar** y rellena el formulario. Norix crea las claves internas de n8n y Umami si las dejas vacías.
4. Se abre la página de la aplicación. Si no hay ningún servidor conectado, espera a que haya uno.

> - El puerto de una aplicación está abierto para cualquiera que llegue al servidor. Termina la configuración de Gitea o Uptime Kuma nada más desplegar: hasta entonces puede hacerla cualquiera.
> - Los datos de cada plantilla están en un [volumen](./volumes.md), así que siguen ahí cuando cambias la aplicación. RabbitMQ no tiene: sus colas se pierden cuando se sustituye el contenedor.

## API

- `ProjectService.ListAppTemplates`: el catálogo. `required` dice qué variables necesitan un valor.
- `ProjectService.DeployAppTemplate`: crea y despliega la aplicación. Responde `InvalidArgument` si falta un valor obligatorio.

## Añadir una plantilla

Un fichero en `control-plane/internal/apptemplates/templates/`:

| Campo | Significado |
|---|---|
| `id`, `name`, `category`, `description`, `notes` | Lo que muestra el catálogo |
| `image`, `container_port`, `cpu_shares`, `memory_limit_mb`, `default_workload_name` | La aplicación |
| `volumes[]`: `name`, `path` | Carpetas que conservan sus datos |
| `readiness` | Cómo comprueba Norix que responde: `http` (por defecto) o `tcp`, para programas que no son una web |
| `env[]`: `key`, `value`, `description` | Variables |
| `env[].secret` | Oculta, y sale en el formulario |
| `env[].required` | Sin ella no se despliega. Úsalo en todas las contraseñas |
| `env[].generate` | Norix crea un valor aleatorio si está vacía |

La imagen debe arrancar sin argumentos. Comprueba que todas las plantillas arrancan:

```bash
cd control-plane && NORIX_TEST_TEMPLATES=1 go test ./internal/apptemplates -run TestEveryTemplateStarts -v -timeout 40m
```
