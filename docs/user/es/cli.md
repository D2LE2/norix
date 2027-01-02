# CLI (`norix`)

El CLI de Norix está escrito en **Rust** ([ADR-005](../../adr/ADR-005-rust-cli.md)). Usa la misma API Connect que el dashboard.

## Instalar

Desde el fichero de la release (`norix-cli-linux-amd64` o `arm64`):

```bash
TAG=v1.0.0-rc.1
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/norix-cli-linux-${ARCH}"
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/SHA256SUMS"
sha256sum -c SHA256SUMS --ignore-missing && sudo install -m 755 "norix-cli-linux-${ARCH}" /usr/local/bin/norix
```

O compílalo desde el código:

```bash
cd cli && cargo build --release
sudo install -m 755 target/release/norix /usr/local/bin/norix
```

## Inicio rápido

Crea primero un token de acceso personal (PAT) en el dashboard, como se recomienda en [Acceso y equipos](./access.md#tokens-de-acceso-personal-pat), e inicia sesión con él. `norix login` guarda el token en `~/.norix/token`; también puedes pasar `--token` o definir `NORIX_TOKEN` en cada llamada.

```bash
export NORIX_API=https://norix.example.com   # URL base del control plane, sin sufijo /api
export NORIX_PAT='norix_pat_…'                # no publiques ni pegues tokens reales
norix login --token "$NORIX_PAT"
norix health
norix projects list --output json
norix nodes
norix deploy --project "$PROJECT_ID" --name web --image nginx:alpine --port 80
norix logs --workload-id "$WORKLOAD_ID" --follow
norix rollback --workload-id "$WORKLOAD_ID"   # release anterior
```

Para poner una imagen nueva en una app que ya existe, usa su id. Sin `--port` conserva el puerto que tiene:

```bash
norix deploy --project "$PROJECT_ID" --name web --workload-id "$WORKLOAD_ID" --image nginx:1.27-alpine
```

Una app que se despliega desde Git no admite `--image`.

## Comandos

Opciones globales: `--api` (variable `NORIX_API`, por defecto `http://127.0.0.1:8080`), `--token` (variable `NORIX_TOKEN`; si falta, se usa `~/.norix/token`) y `--output text|json`. Ejecuta `norix <comando> --help` para ver todos los flags.

| Comando | Qué hace |
|---|---|
| `norix health` | Llama a `GET /healthz` en el panel. |
| `norix login --token <PAT>` | Guarda el token en `~/.norix/token` (modo `0600`). |
| `norix projects list` | Lista los proyectos que puedes ver. |
| `norix workloads list --project <id>` | Lista las apps de un proyecto. |
| `norix deploy --project <id> --name <nombre> [--image <ref>] [--port <n>] [--workload-id <id>]` | Crea una app y la despliega, o despliega la de `--workload-id`. Una nueva usa el puerto 80 por defecto. |
| `norix stop --workload-id <id>` | Pide al agent que elimine el contenedor; la fila de la app se conserva. |
| `norix logs --workload-id <id> [--tail 100] [--follow] [--interval 2]` | Muestra las últimas líneas de log; `--follow` (`-f`) sigue consultando cada `--interval` segundos. |
| `norix env --workload-id <id>` | Revela las variables de entorno en claro (owner/admin; queda auditado). |
| `norix domains --project <id>` | Lista los dominios de un proyecto. |
| `norix domain-proof [on\|off]` | Si un dominio nuevo necesita un código en su DNS antes de abrir. Solo lo cambia el propietario. Mira [Demostrar que un dominio es tuyo](./domains.md#demostrar-que-un-dominio-es-tuyo). |
| `norix nodes` | Lista los nodos y dice cuáles están en pausa (`cordoned`) o vaciándose (`draining`). |
| `norix nodes cordon <nodo>` / `uncordon <nodo>` | Pone el nodo en pausa: no recibe apps nuevas. O vuelve a usarlo. `<nodo>` es su nombre o su id. |
| `norix nodes drain <nodo>` / `undrain <nodo>` | Vacía el nodo: sus apps pasan a otros nodos. O deja de hacerlo. Dice qué se queda porque tiene datos ahí. Los sandboxes se quedan hasta que acaba su tiempo; `--destroy-sandboxes` los destruye ya, con sus archivos. |
| `norix nodes clean <nodo>` | Enseña las [imágenes que nadie necesita](./ops.md#el-disco-de-cada-nodo) en el nodo. Con `--yes` las borra (owner/admin). |
| `norix nodes delete <nodo> --yes` | Quita un nodo vacío (owner/admin). Mientras el nodo tenga algo, se niega y dice qué es. |
| `norix cron ls\|run\|history\|logs` | Lista las tareas programadas, ejecuta una ahora, y enseña cómo acabaron sus ejecuciones y lo que escribieron. Mira [Tareas programadas](./cron-jobs.md). |
| `norix drains ls\|add\|on\|off\|delete` | Envía los logs, las métricas y las trazas de las apps, y lo que escriben los sandboxes, a otro sitio, y dice qué ha llegado. Mira [Logs fuera de Norix](./log-drains.md). |
| `norix databases ls\|show\|memory`, `norix databases replica add\|rm\|promote` | Las bases de datos, y una copia viva de una PostgreSQL en otro servidor. Mira [Una réplica viva](./databases.md#una-réplica-viva-en-otro-servidor). |
| `norix secrets ls\|vault\|aws\|check\|redeploy\|delete` | Conecta Vault, OpenBao o AWS Secrets Manager, para que una variable diga dónde está un secreto. Mira [Secretos de Vault o AWS](./external-secrets.md). |
| `norix audit ls\|add\|on\|off\|delete` | Envía la auditoría a un SIEM o un bucket según se escribe, y dice qué espera. Mira [Enviar la auditoría a otro sistema](./audit-export.md). |
| `norix identity show\|on\|off\|rotate` | Da a una app un token para entrar en AWS, Google Cloud o Vault sin una clave guardada. Mira [Entrar en una nube sin claves guardadas](./workload-identity.md). |
| `norix idle on\|off\|wake --workload-id <id>` | Apaga una app cuando nadie la visita, con `--after 15m`, y la enciende con la siguiente visita. Mira [Apps que se apagan sin visitas](./idle-apps.md). |
| `norix volume ls\|backup\|restore\|schedule\|delete-backup --workload-id <id>` | Hace copias de los volúmenes de una app, también automáticas, y las restaura. Mira [Volúmenes](./volumes.md#copias). |
| `norix releases --workload-id <id> [--limit 20]` | Lista el historial de releases de una app. |
| `norix rollback --workload-id <id> [--release-id <id> \| --previous <n>]` | Vuelve a una release concreta o a la n-ésima release anterior (`--previous` vale `1` por defecto). |
| `norix sandbox ls --project <id>` | Lista los sandboxes de un proyecto. |
| `norix sandbox create --project <id> --name <name>` | Crea un sandbox que se queda hasta que se acaba su tiempo. `--isolation`, `--idle`, `--allow`, `--env`, `--secret` y más: `--help`. |
| `norix sandbox exec --id <sandbox> -- <command…>` | Ejecuta un comando y muestra su salida mientras corre. `<sandbox>` es su id o su nombre; `-i` envía lo que el comando recibe. |
| `norix sandbox shell --id <sandbox>` | Abre una terminal en él. Si se corta la conexión, se conecta otra vez. `--session <nombre>` le da un nombre, para volver más tarde. |
| `norix sandbox cp <from> <to>` | Copia un archivo: `cp data.csv lab:/root/`, o `cp lab:/root/out.csv .` |
| `norix sandbox ps\|logs\|signal --id <sandbox>` | Sus programas en segundo plano, de `exec --background`: la lista, lo que escribieron y cómo terminarlos. |
| `norix sandbox files --id <sandbox> [--stat\|--make-dir\|--rm [--recursive]] <ruta>` | Lista una carpeta, o mira, crea o borra una. |
| `norix sandbox stop\|start\|pause\|extend --id <sandbox>` | Su vida. `start` también continúa uno en pausa. |
| `norix sandbox fork --id <sandbox> [--count <n>]` | Más sandboxes como él, que empiezan donde está ahora. |
| `norix sandbox egress\|ports\|credentials --id <sandbox>` | Lo que puede alcanzar, las direcciones de sus puertos y las claves que el nodo añade a sus llamadas. |
| `norix sandbox snapshot create\|ls\|restore\|rm` | Copias: con `--memory`, también de sus programas; con `--outside`, también fuera del nodo. `restore <copia> --name <nombre>` crea un sandbox nuevo. |
| `norix sandbox template build\|ls\|show\|rebuild\|rm` | Con qué arrancan los sandboxes. `rebuild` hace la siguiente versión con lo que tenía la última. |
| `norix sandbox pool set\|ls` | Sandboxes que están arrancados antes de que los pidas. |
| `norix sandbox volume create\|ls\|rm` | Archivos que se quedan cuando un sandbox termina. |
| `norix sandbox events\|destinations\|stats --id <sandbox>` | Qué pasó, adónde fue y qué usa ahora. |
| `norix sandbox usage [--days <n>] [--by project\|sandbox\|day]` | Lo que usaron los sandboxes. |
| `norix sandbox limits`, `policy set\|ls\|requests\|approve\|refuse`, `place`, `agents` | Los límites de la red, las reglas de la organización, dónde arrancaría un sandbox y por qué, y los agentes de código. |
| `norix sandbox kill --id <sandbox>` | Destruye un sandbox, con sus archivos. |
| `norix sandbox run --project <id> -- <comando…>` | Crea un sandbox, ejecuta el comando, lo destruye y termina con el código de salida remoto. Ver [Sandboxes](./sandboxes.md). |
| `norix doctor [--ports 80,443,8080] [--domain <host>] [--disk-path /]` | Comprobación de solo lectura de los requisitos de este host; no necesita token ni panel. |
| `norix completions <shell>` | Imprime los completions de la shell. |

Cuando algo falla, el comando escribe una frase en la salida de error y termina con el código `1`.

Completions:

```bash
norix completions bash > /etc/bash_completion.d/norix
```

Los errores de los sandboxes terminan con un motivo que no cambia, para tus scripts: `(failed_precondition, NO_NODE)`. [Los motivos](./sandboxes.md#api).

## Lo que solo hace el panel

La CLI cubre el trabajo diario y la automatización. Para lo demás, usa el panel. La API lo tiene todo, con el mismo token.

| Área | CLI | Solo en el panel |
|---|---|---|
| Apps | crear desde una imagen, desplegar, parar, logs, versiones, volver atrás, copias de volúmenes | cambiar los ajustes, borrar, desplegar desde Git, Compose, plantillas |
| Variables | leer las de una app | cambiarlas, variables compartidas |
| Dominios | listar | añadir, quitar |
| Nodos | listar, pausar, vaciar, quitar | añadir, cambiar o revocar la credencial, actualizar el agente, terminal |
| Proyectos y entornos | listar proyectos | crear, cambiar, borrar |
| Bases de datos y copias | no | todo |
| Equipos, accesos, métricas, alertas | no | todo |
| Sandboxes (beta) | todo | |

## Seguridad

- El token en `~/.norix/token` queda con modo `0600`.
- `norix env` revela secretos y queda auditado (owner/admin).
- En producción usa HTTPS; HTTP en loopback vale para labs locales.
