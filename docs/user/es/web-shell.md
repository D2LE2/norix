# Shell web (host del nodo + app)

Terminales interactivos para operadores (owner/admin). Diseño: [ADR-006](../../adr/ADR-006-node-web-shell.md). English: [../web-shell.md](../web-shell.md).

## Puntos de entrada

| Dónde | Modo | Notas |
|---|---|---|
| **Nodos → nodo → Shell** | Host | Solo opt-in (`NORIX_NODE_HOST_SHELL=1` en CP **y** agente). La UI pide una segunda confirmación. Sin campo de app ID. |
| **Proyectos → app → Terminal** | App | `docker exec` en el contenedor de esa app en su nodo asignado. |

Ruta: **browser → panel (sesión/PAT) → agente (node token)**. El browser no habla con el agente.

## Activar

```bash
# control plane
export NORIX_WEB_SHELL=1
# opcional: shell en el host del worker (alto privilegio)
# export NORIX_NODE_HOST_SHELL=1
```

Reinicia el panel y actualiza los agentes: uno anterior no conecta nunca. Actualiza el panel **antes** que sus agentes. `GET /status` → `features.web_shell: true` (y `host_shell` si el host está habilitado). El agente se reconecta a `/api/agent/shell-ws` solo. Para modo host, pon también `NORIX_NODE_HOST_SHELL=1` en el agente.

Si tienes un proxy delante del panel, tiene que dejar pasar los WebSocket.

## Qué esperar

- Funcionan los colores, los acentos, `Ctrl+C`, `vi` o `top`. El terminal sigue el tamaño de la ventana.
- Cada página tiene su propio terminal: hasta 4 por nodo y 16 por organización.
- Al cerrar la página o pulsar **Desconectar**, terminan sus programas. Uno que se lanzó con `nohup` se queda.
- Con varias réplicas o durante una actualización, se abre en el contenedor más nuevo de la app en ese nodo.
- La imagen necesita `/bin/sh`. Una que no lo tiene, como las distroless, no tiene terminal.

## Si no conecta

La página lo dice a los 15 segundos, y el agente escribe el motivo en su registro, una vez por motivo:

```bash
journalctl -u norix-agent | grep terminal
```

Con varias copias del panel, la página y el agente tienen que llegar a la misma.

## Seguridad

- Solo roles mutadores (`owner` / `admin`); member denegado.
- Solo la persona que abrió una sesión puede usarla, y en una sola página. Cada 30 segundos el panel comprueba que su sesión y su rol siguen siendo válidos.
- La clave de la sesión no viaja en la dirección, así que no acaba en los registros de un proxy.
- Shells allowlist: `/bin/sh`, `/bin/bash`, `/bin/ash`.
- Sesiones con idle TTL (~30 min); auditoría `shell.open` / `shell.attach` / `shell.close` con `mode=host|workload`.
- Prefiere app → Terminal (exec en contenedor). Host shell ≈ root en el worker.
