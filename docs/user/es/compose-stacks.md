# Stacks de Compose

Un **stack de compose** es un `docker-compose.yml` de Git que Norix ejecuta como una sola unidad. El agente clona el repositorio y ejecuta `docker compose up` con el archivo tal cual. Los volúmenes, `command`, `entrypoint`, healthchecks, condiciones de `depends_on`, trabajos con `restart: "no"` y los bind mounts relativos se comportan igual que en tu laptop.

## Desplegar un stack

1. Abre un proyecto → **Nuevo recurso** → **Compose**.
2. Pega el enlace del repositorio. El nombre se rellena solo. En **Más opciones** puedes cambiar la rama y la ruta del archivo Compose, por ejemplo `deploy/docker-compose.yml`.
3. Opcional, también en **Más opciones**:
   - **Servicios abiertos a la red**: nombres de servicio separados por comas que mantienen sus puertos publicados en el host. Todos los demás son internos.
   - **Dominios**: un `servicio=hostname` por línea. Norix enruta ese hostname a ese servicio por HTTPS/WSS (ver [Dominios](#dominios)).
   - **Variables**: un `NOMBRE=valor` por línea para la interpolación `${NOMBRE}` (ver [Variables](#variables)).
4. Elige:
   - **Desplegar**: lo encola ahora. Úsalo para repositorios privados que solo el agente puede clonar (clave SSH en el nodo).
   - **Ver sus servicios**: el panel clona el repo y lista primero los servicios. Necesita un repositorio que el panel pueda alcanzar.
5. El stack tiene su propia página, con su estado y cada servicio. En el proyecto es una fila más de la tabla. Un nodo con Docker lo toma en su siguiente aviso.

Lo que ejecuta el agente, en `<workdir del agente>/stacks/<prefijo del stack id>/`:

```bash
git init src; git -C src fetch --depth 1 <url> <ref>; git -C src reset --hard FETCH_HEAD   # igual en los despliegues siguientes
docker compose -p norix-<prefijo del stack id> --env-file stack.env \
  -f src/<archivo compose> -f norix.override.yml \
  up -d --build --remove-orphans
```

`norix.override.yml` lo genera Norix. Etiqueta cada servicio, se une a la red de su entorno, fija los aliases de servicio y quita los puertos del host de los servicios internos. `stack.env` contiene las variables para la interpolación. Se escribe con modo `0600` y se borra tras cada app. El checkout se conserva entre despliegues para que los bind mounts relativos mantengan sus datos.

## Estado

| Estado del stack | Significado |
|---|---|
| `pending` | Esperando un nodo, o el siguiente aviso tras una acción. |
| `deploying` | `docker compose up` está en marcha, o un servicio sigue en `created` / health `starting`. |
| `running` | Todos los servicios están corriendo y no están unhealthy. Un trabajo de una sola vez que terminó con código 0 cuenta como **Completed**. |
| `degraded` | Un servicio está reiniciando, unhealthy o terminó con código distinto de cero. |
| `stopped` | El stack se detuvo o no existe ningún contenedor. |
| `failed` | El último despliegue falló (clone, `compose config`, variable faltante, bind fuera de la allowlist, build o `up`). Su página muestra el error. Corrígelo y pulsa **Desplegar**. |
| `removing` | `docker compose down` está en marcha. |

El build y el `up` corren en segundo plano, así que el agente sigue enviando avisos durante builds largos. El timeout por defecto es una hora. Cámbialo con `NORIX_COMPOSE_UP_TIMEOUT_SECS` en el agente (60–21600).

## Lo que gasta

Su página tiene **Consumo**: el procesador y la memoria de todos sus servicios juntos, durante la última hora, comparados con el servidor. La tabla de servicios dice lo que gasta cada uno ahora, con todos sus contenedores, y su límite. Uno parado no tiene número.

Norix no cambia tu archivo. Para limitar un servicio, escríbelo ahí y despliega otra vez:

```yaml
services:
  cache:
    image: redis:7-alpine
    mem_limit: 512m
```

`deploy.resources.limits.memory` también funciona. Cuando un servicio usa el 90 % de su límite, la página dice cuál es.

## Red

Un stack es del entorno donde lo creas. Todos los stacks y apps de un entorno comparten una red Docker, y los stacks están en el mismo nodo. La red de Producción es `norix-p-<id del proyecto en hex>`; los demás entornos tienen la suya ([Entornos](./environments-variables.md)). El resto de su entorno llega a cada servicio con dos nombres, y otro entorno no:

- `<servicio>`: el nombre del archivo compose, por ejemplo `db`.
- `<proyecto compose>-<servicio>`, por ejemplo `norix-3f2504e0-db`. Usa este cuando quieras un nombre que no pueda chocar.

Un stack también puede unirse a una red que ya existe en el nodo. Decláralo en el archivo compose como `external: true`. Norix conserva los aliases que definas en esa red. Así un stack puede llegar a una base de datos compartida sin publicar un puerto.

## Servicios públicos e internos

Los servicios son **internos por defecto**: Norix quita sus puertos del host (`ports: !reset []`), así que solo son alcanzables en la red de su entorno. Pon un servicio en **Servicios abiertos a la red** para conservar sus puertos publicados tal como están en el archivo compose.

## Dominios

Un dominio envía el tráfico HTTPS (y WebSocket `wss://`) de un hostname a un servicio:

```text
web=app.example.com
api=api.example.com
```

Requisitos:

- El servicio debe declarar un puerto de contenedor en el archivo compose (`ports` o `expose`). Sin puerto, Norix omite el dominio.
- El nodo que ejecuta el stack debe tener también el edge Caddy local (el contenedor con la etiqueta `caddy`). Norix une Caddy a la red del entorno y enruta a `http://norix-<id>-<servicio>:<puerto>`.
- El registro DNS del hostname debe apuntar al edge del nodo. Caddy gestiona el certificado TLS.

Las rutas se reemplazan completas en cada plan del edge, así que un stack parado o eliminado sale de Caddy en el siguiente plan.

## Variables

Define variables en el formulario o en **Ajustes** de su página. Los valores son de solo escritura:

- Los valores se envían una vez y se guardan cifrados (AES-GCM). La API devuelve solo nombres, y su página los lista sin valores.
- Para cambiar un valor, vuelve a enviarlo. Para borrar una variable, envía `NOMBRE=` (valor vacío).
- La interpolación funciona como siempre: `${DB_PASSWORD}`, `${DB_PASSWORD:-default}`. Una variable obligatoria que falta (`${DB_PASSWORD:?required}`) hace fallar el despliegue y nombra la variable.
- `SERVICE_PASSWORD_<NOMBRE>` (32 caracteres alfanuméricos) y `SERVICE_BASE64_<NOMBRE>` (32 bytes aleatorios en base64) se **generan una sola vez** cuando el archivo los referencia, y se reutilizan en cada despliegue posterior. Sus valores no se muestran en la UI. Se guardan cifrados en el panel y en `generated.json` (modo `0600`) en el nodo.

Norix pasa sus variables con `--env-file`, así que un `.env` versionado en el repo **no** se lee. Pon los valores por defecto no secretos en el archivo compose (`${VAR:-default}`).

## Qué no puede pedir un stack

El archivo viene de un repositorio, así que Norix rechaza las opciones que dan el control del servidor o acceso a archivos de fuera del repositorio. El despliegue falla antes de arrancar nada y el error dice qué opción es.

| No se permite | Ejemplos |
|---|---|
| Acceso al servidor | `privileged`, `devices`, `use_api_socket`, `pid: host`, `ipc: host`, `network_mode: host`, `userns_mode: host`, la red `host`, `security_opt` distinto de `no-new-privileges` |
| Contenedores, volúmenes y redes de otros | `network_mode: container:…`, `volumes_from: container:…`, volúmenes y redes cuyo nombre empieza por `norix-`, etiquetas que empiezan por `norix.`, un `container_name` que empieza por `norix-` |
| Archivos de fuera del repositorio | `env_file`, `include`, `extends`, `secrets`, `configs`, contextos de build y volúmenes con `driver_opts` que apuntan a una carpeta del servidor |
| Rutas que solo se conocen después | Variables o direcciones remotas en `include`, `extends` y `env_file` |
| Permisos extra al construir | `build.privileged`, `build.ssh`, `build.entitlements`, `build.network: host` |
| Cambiar las carpetas de otro servicio | Un servicio que puede escribir en `./data` mientras otro monta `./data/config`. Añade `read_only: true` (`:ro`) al primero, o usa un volumen con nombre |

`cap_add` acepta las capacidades que Docker da por defecto y `IPC_LOCK`, `NET_ADMIN`, `NET_BROADCAST`, `SYS_NICE`, `SYS_PTRACE` y `SYS_RESOURCE`.

Tres cosas más:

- La imagen de un servicio con `build` se llama como el stack y el servicio. El nombre de `image` solo se usa dentro del archivo.
- Las variables del agente (`NORIX_…`) no están disponibles en el archivo. Escribe las que necesites en las **Variables** del stack.
- Mientras Norix lee la versión nueva, los servicios que escriben en la carpeta del repositorio quedan en pausa un momento. Si pueden escribir por encima de un archivo que usa la versión nueva, por ejemplo con `.:/app`, el stack se para hasta que arranca la versión nueva.

Las mismas reglas valen para una app que Norix construye con un archivo de Compose.

Si confías en todos los repositorios que despliegas en un servidor, pon `NORIX_COMPOSE_ALLOW_HOST_ACCESS=1` en el entorno de su agent y reinícialo. Esto desactiva todas las comprobaciones de esta sección en ese servidor. Los bind mounts tienen su propia lista (consulta [Volúmenes y borrado](#volúmenes-y-borrado)).

## Volúmenes y borrado

Su página lista cada volumen que usa el stack como `named` o `bind`.

| Botón | Ejecuta el agente |
|---|---|
| **Arrancar** / **Desplegar** | `git fetch` + `docker compose up -d --build --remove-orphans` |
| **Parar** | `docker compose stop` |
| **Zona de peligro** → **Borrar** | `docker compose down --remove-orphans`. **Los volúmenes nombrados y el checkout se conservan.** |
| Lo mismo, con **Borrar también sus volúmenes** marcado (pide el nombre) | `docker compose down --remove-orphans --volumes`, y después borra el checkout. **No se puede deshacer.** |

Otras reglas:

- Un bind mount debe quedar dentro del checkout o dentro de una ruta de `NORIX_COMPOSE_BIND_ALLOWLIST` del agente (rutas absolutas separadas por comas). Si no, el despliegue falla antes de `up`.
- Si `git fetch` falla, el agente conserva el checkout y reporta el error. Nunca borra datos de bind para recuperarse.

Cada acción suma uno a la versión que el agente tiene que aplicar.

## Logs

**Registro** en su página muestra las últimas líneas por servicio, más **salida del despliegue** (clone, build y `up`). Las líneas siguen la política de [retención de logs](./ops.md#retención-de-logs): cada servicio cuenta como una app. Los valores secretos se redactan de la salida.

## Ubicación

Todos los stacks de un entorno corren en el **mismo nodo**, así que pueden compartir su red. Un stack se queda en su nodo. Norix no lo mueve, porque sus volúmenes viven ahí.

## Repositorios privados

Lo mejor es una [clave de despliegue](./deploy-keys.md) del stack. Sin ella, el agente clona como el usuario que ejecuta `norix-agent`, con `GIT_TERMINAL_PROMPT=0`: añade una clave de solo lectura en `~/.ssh` de ese usuario y usa una URL SSH (`git@github.com:org/repo.git`). No pongas tokens en la URL: acaban en los ajustes de git del nodo. Norix redacta `user:token@` de la salida de git en los logs.

## Legado: dividir en apps

Tras **Ver sus servicios**, **Dividir en apps (forma antigua)** sigue convirtiendo cada servicio en una app de Norix separada (comportamiento antiguo). Ese modo ignora volúmenes, comandos, healthchecks, `restart`, y las funciones de red y variables de arriba. Úsalo solo para stacks simples de solo imágenes que necesiten escalado o rolling updates por servicio.
