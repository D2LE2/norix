# Shell web del nodo

Terminal interactivo en **Nodes → nodo → Shell** (owner/admin). Diseño: [ADR-006](../../adr/ADR-006-node-web-shell.md). English: [../web-shell.md](../web-shell.md).

## Activar

```bash
# control plane
export NORIX_WEB_SHELL=1
# opcional: shell en el host del worker (alto privilegio)
# export NORIX_NODE_HOST_SHELL=1
```

Reinicia el control plane. `GET /status` → `features.web_shell: true`. El agente se reconecta a `/api/agent/shell-ws` solo.

## Modos

| Modo | Comportamiento |
|---|---|
| **Workload** (default) | `docker exec -i` al contenedor Norix de ese workload en el nodo |
| **Host** | Shell en el host del agente — solo si `NORIX_NODE_HOST_SHELL=1` en CP **y** agente |

Ruta: **browser → control plane (sesión/PAT) → agente (node token)**. El browser no habla con el agente.

## Seguridad

- Solo roles mutadores (`owner` / `admin`).
- Shells allowlist: `/bin/sh`, `/bin/bash`, `/bin/ash`.
- Sesiones con idle TTL (~30 min); auditoría `shell.open` / `shell.attach` / `shell.close`.
- Prefiere modo workload. Host shell ≈ root en el worker.
