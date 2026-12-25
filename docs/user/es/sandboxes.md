# Sandboxes

Entornos efímeros aislados para comandos puntuales (`#50`). Aplican cuotas y TTL; el control plane destruye sandboxes caducados en segundo plano.

## CLI (`norix sandbox`)

Autentícate con un PAT (`norix login --token …` o `NORIX_TOKEN`).

```bash
# One-shot: crear → ejecutar → destruir (imprime salida; el exit code es el del comando)
norix sandbox run --project <project-id> -- echo hello

# Sandbox de larga duración
norix sandbox create --project <project-id> --name lab --ttl 1800 --template python
norix sandbox exec --id <sandbox-id> -- python -c 'print(1+1)'
norix sandbox list --project <project-id>
norix sandbox destroy --id <sandbox-id>
```

Flags útiles:

| Flag | Se aplica a | Default | Significado |
|---|---|---|---|
| `--timeout` | `run`, `exec` | `60` | Tope blando de ejecución en segundos (máximo 600). |
| `--template` | `run`, `create` | `blank` | Pista de imagen: `python`, `node`, `go`, `container` o `blank`. |
| `--ttl` | `run`, `create` | `600` (`run`) / `3600` (`create`) | TTL de seguridad por si falla la limpieza. |
| `--egress` | `run`, `create` | `restricted` | Modo de salida de red del sandbox. |

Los comandos se ejecutan siempre en un contenedor. La opción `--prefer-microvm` se sigue aceptando, pero no tiene efecto, y la salida lo indica.

Salida JSON: `norix --output json sandbox run …`.

## API

Connect JSON (misma auth que el resto del control plane):

- `v1.SandboxService/ListSandboxes`
- `v1.SandboxService/CreateSandbox`
- `v1.SandboxService/ExecSandbox` (`timeoutSeconds` opcional)
- `v1.SandboxService/DestroySandbox`
- `v1.SandboxService/RunSandbox` — create → exec → destroy en una llamada

Las cuotas blandas de equipo (`max_sandboxes`, CPU, memoria) responden `FailedPrecondition` si se superan. Los topes duros de entorno (`NORIX_MAX_*`) siguen aplicando.

## Aislamiento: contenedor vs micro-VM

| Runtime | Cuándo |
|---|---|
| **container** (docker/nerdctl) | Siempre. Un contenedor por sandbox, sin red salvo con egress `open` |
| **microvm** | Todavía no disponible para sandboxes. La micro-VM arranca, pero no puede recibir tu comando ([#342](https://github.com/D2LE2/norix/issues/342)) |

Un contenedor comparte el kernel del servidor. No uses los sandboxes para código en el que no confías.

## Límites

| Ajuste | Por defecto | Máximo |
|---|---|---|
| CPU | 1 | 64 |
| Memoria | 512 MB | 262144 MB |
| TTL | 1 hora | 7 días |
| Salida de un comando | | 1 MiB; el resto se descarta |
| Procesos | | 512 |

- Los sandboxes se ejecutan en el servidor del control plane y necesitan Docker allí. Si el control plane no tiene acceso a Docker, crear un sandbox falla. Consulta [socket de Docker](./docker-socket.md).
- El contenedor se elimina al destruir el sandbox, y termina solo cuando acaba el TTL.
- Un comando que tarda demasiado se detiene y devuelve el código de salida 124. Los programas que deje en segundo plano pueden seguir hasta que acabe el sandbox.
- `NORIX_SANDBOX_WARM_POOL_SIZE` mantiene algunos sandboxes arrancados por organización, para que los nuevos con los ajustes por defecto estén listos antes. Consumen memoria todo el tiempo. El valor por defecto es 0.

Override de timeout en el control plane: `NORIX_SANDBOX_EXEC_TIMEOUT` (segundos o duración Go, p.ej. `90s`).

## UI

**Sandboxes** en el dashboard lista, crea (TTL/template) y destruye. Para `run` / `exec` con salida en terminal, usa la CLI.
