# Web shell (node host + app)

Interactive terminals for operators (owner/admin). Design: [ADR-006](../adr/ADR-006-node-web-shell.md). Español: [es/web-shell.md](./es/web-shell.md).

## Entry points

| Where | Mode | Notes |
|---|---|---|
| **Nodes → node → Shell** | Host | Opt-in only (`NORIX_NODE_HOST_SHELL=1` on CP **and** agent). UI asks for a second confirmation. No app ID field. |
| **Projects → app → Terminal** | App | `docker exec` into that app’s container on its assigned node. |

Traffic path: **browser → panel (session/PAT) → agent (node token)**. The browser never dials the agent.

## Enable

```bash
# control plane
export NORIX_WEB_SHELL=1
# optional: allow host /bin/sh on the worker (high privilege)
# export NORIX_NODE_HOST_SHELL=1
```

Restart the panel. `GET /status` → `features.web_shell: true` (and `host_shell` when host is enabled). The agent reconnects to `/api/agent/shell-ws` automatically. For host mode, set `NORIX_NODE_HOST_SHELL=1` on the agent too.

## Security notes

- Mutator role only (`owner` / `admin`); member is deny.
- Allowlisted shells: `/bin/sh`, `/bin/bash`, `/bin/ash`.
- Sessions idle-expire (~30 minutes); audit events `shell.open` / `shell.attach` / `shell.close` include `mode=host|workload`.
- Prefer App → Terminal (container exec). Host shell ≈ root on the worker.
