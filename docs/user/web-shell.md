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

Restart the panel, and update the agents: an older agent never connects. Update the panel **before** its agents. `GET /status` → `features.web_shell: true` (and `host_shell` when host is enabled). The agent reconnects to `/api/agent/shell-ws` automatically. For host mode, set `NORIX_NODE_HOST_SHELL=1` on the agent too.

If you have a proxy in front of the panel, it has to let WebSockets through.

## What to expect

- Colors, accents, `Ctrl+C`, `vi` or `top` work. The terminal follows the size of the window.
- Each page has its own terminal: up to 4 for each node, and 16 for each organization.
- When you close the page or select **Disconnect**, its programs end. One started with `nohup` stays.
- With several replicas or during an update, it opens in the newest container of the app on that node.
- The image needs `/bin/sh`. An image without it, such as a distroless one, has no terminal.

## If it does not connect

The page says it after 15 seconds, and the agent writes the reason in its log, once for each reason:

```bash
journalctl -u norix-agent | grep terminal
```

With several copies of the panel, the page and the agent have to reach the same one.

## Security notes

- Mutator role only (`owner` / `admin`); member is deny.
- Only the person who opened a session can use it, and only in one page. Every 30 seconds the panel checks that their session and their role are still valid.
- The key of the session does not travel in the address, so it does not end in the logs of a proxy.
- Allowlisted shells: `/bin/sh`, `/bin/bash`, `/bin/ash`.
- Sessions idle-expire (~30 minutes); audit events `shell.open` / `shell.attach` / `shell.close` include `mode=host|workload`.
- Prefer App → Terminal (container exec). Host shell ≈ root on the worker.
