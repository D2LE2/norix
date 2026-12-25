# CLI (`norix`)

El CLI de Norix está escrito en **Rust** ([ADR-005](../../adr/ADR-005-rust-cli.md)). Usa la misma API Connect que el dashboard.

## Instalar

Desde el fichero de la release (`norix-cli-linux-amd64` o `arm64`):

```bash
TAG=v1.0.0-beta.5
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
| `norix health` | Llama a `GET /healthz` en el control plane. |
| `norix login --token <PAT>` | Guarda el token en `~/.norix/token` (modo `0600`). |
| `norix projects list` | Lista los proyectos que puedes ver. |
| `norix workloads list --project <id>` | Lista los workloads de un proyecto. |
| `norix deploy --project <id> --name <nombre> [--image <ref>] [--port <n>] [--workload-id <id>]` | Crea un workload y lo despliega, o despliega el de `--workload-id`. Uno nuevo usa el puerto 80 por defecto. |
| `norix stop --workload-id <id>` | Pide al agent que elimine el contenedor; la fila del workload se conserva. |
| `norix logs --workload-id <id> [--tail 100] [--follow] [--interval 2]` | Muestra las últimas líneas de log; `--follow` (`-f`) sigue consultando cada `--interval` segundos. |
| `norix env --workload-id <id>` | Revela las variables de entorno en claro (owner/admin; queda auditado). |
| `norix domains --project <id>` | Lista los dominios de un proyecto. |
| `norix nodes` | Lista los nodos registrados. |
| `norix releases --workload-id <id> [--limit 20]` | Lista el historial de releases de un workload. |
| `norix rollback --workload-id <id> [--release-id <id> \| --previous <n>]` | Vuelve a una release concreta o a la n-ésima release anterior (`--previous` vale `1` por defecto). |
| `norix sandbox list --project <id>` | Lista los sandboxes de un proyecto. |
| `norix sandbox create --project <id> --name <nombre>` | Crea un sandbox de larga duración (se aplican TTL y cuotas). |
| `norix sandbox exec --id <id> -- <comando…>` | Ejecuta un comando dentro de un sandbox existente. |
| `norix sandbox destroy --id <id>` | Destruye un sandbox. |
| `norix sandbox run --project <id> -- <comando…>` | Crea un sandbox, ejecuta el comando, lo destruye y termina con el código de salida remoto. Ver [Sandboxes](./sandboxes.md). |
| `norix doctor [--ports 80,443,8080] [--domain <host>] [--disk-path /]` | Comprobación de solo lectura de los requisitos de este host; no necesita token ni control plane. |
| `norix completions <shell>` | Imprime los completions de la shell. |

Completions:

```bash
norix completions bash > /etc/bash_completion.d/norix
```

## Seguridad

- El token en `~/.norix/token` queda con modo `0600`.
- `norix env` revela secretos y queda auditado (owner/admin).
- En producción usa HTTPS; HTTP en loopback vale para labs locales.
