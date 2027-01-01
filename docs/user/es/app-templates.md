# Plantillas de apps

Apps ya preparadas que despliegas con un clic. Cada una es una app normal de un proyecto: puedes cambiarla, darle un dominio o borrarla.

## Catálogo

Todas arrancan en amd64 y en arm64: la CI lo prueba cada noche.

| Plantilla | Imagen | Escribes | Base de datos | Memoria máxima | Conviene saber |
|---|---|---|---|---|---|
| Actual Budget | `actualbudget/actual-server:26.12.0-alpine` | — | — | 512 MB | Añade un dominio con HTTPS antes de usarla. La primera vez que la abras, eliges una contraseña. |
| changedetection.io | `ghcr.io/dgtlmoon/changedetection.io:0.71.5` | — | — | 512 MB | Al principio no tiene contraseña. Pon una en sus ajustes nada más abrirla. |
| Directus | `directus/directus:12.8.0` | Contraseña | PostgreSQL | 768 MB | Entra con admin@example.com y tu contraseña. Después cambia el correo en tu perfil. |
| Flowise | `flowiseai/flowise:3.1.4` | — | PostgreSQL | 1536 MB | La primera vez que la abras, creas tu cuenta. |
| FreshRSS | `freshrss/freshrss:1.31.1-alpine` | — | — | 256 MB | La primera vez que la abras, terminas la instalación en su página. Elige SQLite: no necesita nada más. |
| Ghost | `ghost:6.85.2-alpine` | — | MySQL | 512 MB | Añade un dominio, escríbelo en la variable url con https y despliega otra vez. Después crea tu cuenta en /ghost. |
| Gitea | `gitea/gitea:29.0.0` | — | — | 1024 MB | Instalador en la primera visita |
| Grafana | `grafana/grafana:13.4.1` | Contraseña | — | 512 MB | El usuario es admin. |
| Jellyfin | `jellyfin/jellyfin:12.4` | — | — | 2048 MB | La primera vez que la abras, terminas la instalación en su página. Tus películas van en la carpeta /media. |
| linkding | `sissbruecker/linkding:1.47.0-alpine` | Contraseña | — | 512 MB | El usuario es admin. |
| Mealie | `ghcr.io/mealie-recipes/mealie:v3.33.0` | — | — | 1024 MB | El primer usuario es changeme@example.com con la contraseña MyPassword. Cambia las dos cosas nada más entrar. |
| Meilisearch | `getmeili/meilisearch:v1.60.2` | — | — | 1024 MB | Tus apps necesitan su clave, MEILI_MASTER_KEY. Está en las variables de esta app. |
| Memos | `neosmemo/memos:26.11.3` | — | — | 256 MB | La primera cuenta es la del administrador. Créala en cuanto funcione. |
| Metabase | `metabase/metabase:v0.66.4.3` | — | PostgreSQL | 1536 MB | El primer arranque tarda uno o dos minutos. Después creas tu cuenta. |
| n8n | `n8nio/n8n:3.8.4` | — | — | 1024 MB |  |
| Nextcloud | `nextcloud:35.0.4-apache` | — | PostgreSQL | 1024 MB | Añade tu dominio antes de abrirlo: solo responde en la dirección que usas la primera vez. Después creas tu cuenta. |
| NocoDB | `nocodb/nocodb:2026.12.2` | — | — | 1536 MB | La primera cuenta es la del administrador. Créala en cuanto funcione. |
| PostgreSQL 16 (image) | `postgres:16-alpine` | Contraseña | — | 1024 MB | [Bases de datos](./databases.md) además hace copias y mantiene privado el puerto |
| Qdrant | `qdrant/qdrant:v1.21.0` | — | — | 1024 MB | Su página está en /dashboard. Tus apps necesitan su clave, QDRANT__SERVICE__API_KEY. Está en las variables de esta app. |
| RabbitMQ | `rabbitmq:4.4.2-management-alpine` | Contraseña | — | 512 MB | Panel en el 15672. AMQP (5672) solo es para las apps del mismo proyecto |
| Stirling PDF | `stirlingtools/stirling-pdf:3.6.3` | Contraseña | — | 2048 MB | El usuario es admin. |
| Umami | `ghcr.io/umami-software/umami:3.5.1` | — | PostgreSQL | 512 MB | El primer usuario es `admin` / `umami`: cámbialo |
| Uptime Kuma | `louislam/uptime-kuma:2.5.14` | — | — | 512 MB |  |
| Vaultwarden | `vaultwarden/server:1.38.0` | — | — | 512 MB | Necesita HTTPS: añade un dominio |
| WordPress | `wordpress:7.2.0-php8.4-apache` | — | MariaDB | 512 MB | Añade tu dominio antes de abrirlo: WordPress guarda la dirección que usas la primera vez. Después terminas la instalación en su página. |

Si una plantilla tiene **base de datos**, Norix la crea también, en el mismo servidor y con copias diarias. Se llama como la app, con `-db` al final. Al borrar la app, la base de datos se queda.

### Qué vuelve de una copia

Cada noche, una prueba de Norix escribe algo en cada servicio con su propia página o su API, hace una copia, borra sus volúmenes y su base de datos, los restaura y lo vuelve a leer (#798).

- **Qué vuelve:** todo lo de sus [volúmenes](./volumes.md#copias) y lo de su [base de datos](./databases.md#copias). Restaura las dos partes con la app parada, y arráncala después. Es mejor que nadie use la app entre la copia de su base de datos y la de sus archivos, porque son dos copias.
- **Las variables de la app se quedan en Norix**, y algunos servicios no pueden leer sus datos sin ellas: por ejemplo, la clave de n8n o la de Metabase. Si creas la app otra vez en otro sitio, cópialas también.
- **Qué no vuelve:** las colas de RabbitMQ, que no tiene volumen, y lo que pongas en un contenedor fuera de sus volúmenes.
- **Qué comprueba la prueba como archivo, y no con el servicio:** las películas de Jellyfin y su caché, las extensiones de FreshRSS y los archivos de Flowise. Esos servicios no tienen forma de escribir ahí sin un navegador u otros archivos.

El catálogo es corto a propósito: cada plantilla arranca en las pruebas de Norix con esa versión. Los nombres y las marcas son de sus proyectos. Para otras, usa una [imagen o un archivo Compose](./compose-stacks.md).

Para Redis usa [Bases de datos](./databases.md): tiene contraseña y un puerto privado.

## Desplegar

1. Abre **Servicios** en el menú.
2. Elige el **proyecto** y el **entorno**.
3. Elige la app, rellena el formulario y pulsa **Desplegar**. Norix crea las claves internas y la base de datos de las apps que las necesitan.
4. Se abre la página de la app. Hace falta un nodo conectado: si no lo hay, el formulario te lo dice.

> - El puerto de una app está abierto para cualquiera que llegue al servidor. Termina nada más desplegar la configuración de las apps donde la primera visita crea la cuenta: hasta entonces puede hacerla cualquiera.
> - Los datos de cada plantilla están en un [volumen](./volumes.md), así que siguen ahí cuando cambias la app. RabbitMQ no tiene: sus colas se pierden cuando se sustituye el contenedor.

## API

- `ProjectService.ListAppTemplates`: el catálogo. `required` dice qué variables necesitan un valor.
- `ProjectService.DeployAppTemplate`: crea y despliega la app. Responde `InvalidArgument` si falta un valor obligatorio.

## Añadir una plantilla

Un fichero en `control-plane/internal/apptemplates/templates/`:

| Campo | Significado |
|---|---|
| `id`, `name`, `category`, `description`, `notes` | Lo que muestra el catálogo |
| `image`, `container_port`, `cpu_shares`, `memory_limit_mb`, `default_workload_name` | La app |
| `database` | `postgres`, `mysql` o `mariadb`: Norix crea una, y las variables la leen con `{db.url}`, `{db.host}`, `{db.port}`, `{db.user}`, `{db.password}` y `{db.name}` |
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

Di también cómo se escriben y se leen sus datos, en `backup_services_test.go`: sin eso, la CI falla. Después comprueba que vuelve de una copia:

```bash
SERVICES=ghost test/smoke/catalog-backups.sh
```
