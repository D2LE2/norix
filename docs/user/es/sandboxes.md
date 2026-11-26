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

La CLI siempre pide una micro-VM: `run` envía `preferMicrovm: true` y el servidor siempre prefiere micro-VM en `exec`. No existe el flag `--no-prefer-microvm`, y `--template container` no desactiva la preferencia cuando usas la CLI, porque la preferencia explícita tiene prioridad en el servidor. La micro-VM solo se usa si el control plane tiene configurados los assets de micro-VM (ver más abajo); en caso contrario, el comando se ejecuta en un contenedor. Para forzar un contenedor desde tu propio cliente, llama a `RunSandbox` con `template: "container"` y sin `preferMicrovm`, o deja sin definir `NORIX_MICROVM_KERNEL` / `NORIX_MICROVM_ROOTFS` en el control plane.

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
| **container** (docker/nerdctl) | Por defecto. Contenedores warm-pool `norix-sandbox-*` si existen; si no, `docker run --rm` con `--network none` salvo egress `allow`/`open` |
| **microvm** | Preferido si existe `/dev/kvm` **y** `NORIX_MICROVM_KERNEL` + `NORIX_MICROVM_ROOTFS` apuntan a ficheros legibles **y** `cloud-hypervisor` está en `PATH`. Si falla, cae a contenedor. El aislamiento con micro-VM es **experimental**; el trabajo pendiente se sigue en `#340` y `#342` |

Override de timeout en el control plane: `NORIX_SANDBOX_EXEC_TIMEOUT` (segundos o duración Go, p.ej. `90s`).

## UI

**Sandboxes** en el dashboard lista, crea (TTL/template) y destruye. Para `run` / `exec` con salida en terminal, usa la CLI.
