# Shell web (host del nodo + workload)

Terminales interactivos para operadores (owner/admin). Diseño: [ADR-006](../../adr/ADR-006-node-web-shell.md). English: [../web-shell.md](../web-shell.md).

## Puntos de entrada

| Dónde | Modo | Notas |
|---|---|---|
| **Nodos → nodo → Shell** | Host | Solo opt-in (`NORIX_NODE_HOST_SHELL=1` en CP **y** agente). La UI pide una segunda confirmación. Sin campo de workload ID. |
| **Proyectos → aplicación → Terminal** | Workload | `docker exec` en el contenedor de esa aplicación en su nodo asignado. |

Ruta: **browser → control plane (sesión/PAT) → agente (node token)**. El browser no habla con el agente.

## Activar

```bash
# control plane
export NORIX_WEB_SHELL=1
# opcional: shell en el host del worker (alto privilegio)
# export NORIX_NODE_HOST_SHELL=1
```

Reinicia el control plane. `GET /status` → `features.web_shell: true` (y `host_shell` si el host está habilitado). El agente se reconecta a `/api/agent/shell-ws` solo. Para modo host, pon también `NORIX_NODE_HOST_SHELL=1` en el agente.

## Seguridad

- Solo roles mutadores (`owner` / `admin`); member denegado.
- Shells allowlist: `/bin/sh`, `/bin/bash`, `/bin/ash`.
- Sesiones con idle TTL (~30 min); auditoría `shell.open` / `shell.attach` / `shell.close` con `mode=host|workload`.
- Prefiere aplicación → Terminal (exec en contenedor). Host shell ≈ root en el worker.
