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

Flags útiles en `run` / `exec`:

| Flag | Default | Significado |
|---|---|---|
| `--timeout` | `60` | Tope blando de exec (segundos, máx. 600) |
| `--template` | `blank` | Pista de imagen (`python` / `node` / `go` / `blank`). Usa `container` para forzar contenedor |
| `--ttl` | `600` (`run`) / `3600` (`create`) | TTL de seguridad si falla el cleanup |
| `--prefer-microvm` / `--no-prefer-microvm` | preferir | Intentar micro-VM si el CP tiene KVM + assets |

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
| **microvm** | Preferido si existe `/dev/kvm` **y** `NORIX_MICROVM_KERNEL` + `NORIX_MICROVM_ROOTFS` apuntan a ficheros legibles **y** `cloud-hypervisor` está en `PATH`. Si falla, cae a contenedor. Firecracker GA completo está en `#51` / `#46` |

Override de timeout en el control plane: `NORIX_SANDBOX_EXEC_TIMEOUT` (segundos o duración Go, p.ej. `90s`).

## UI

**Sandboxes** en el dashboard lista, crea (TTL/template) y destruye. Para `run` / `exec` con salida en terminal, usa la CLI.
