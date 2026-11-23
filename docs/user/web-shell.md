# Node web shell

Interactive terminal on **Nodes → node → Shell** (owner/admin). Design: [ADR-006](../adr/ADR-006-node-web-shell.md). Español: [es/web-shell.md](./es/web-shell.md).

## Enable

```bash
# control plane
export NORIX_WEB_SHELL=1
# optional: allow host /bin/sh on the worker (high privilege)
# export NORIX_NODE_HOST_SHELL=1
```

Restart the control plane. `GET /status` → `features.web_shell: true`. The agent reconnects to `/api/agent/shell-ws` automatically.

## Modes

| Mode | Behavior |
|---|---|
| **Workload** (default) | `docker exec -i` into the Norix container for that workload ID on the node |
| **Host** | Shell on the agent host — only if `NORIX_NODE_HOST_SHELL=1` on **both** CP and agent |

Traffic path: **browser → control plane (session/PAT) → agent (node token)**. The browser never dials the agent.

## Security notes

- Mutator role only (`owner` / `admin`).
- Allowlisted shells: `/bin/sh`, `/bin/bash`, `/bin/ash`.
- Sessions idle-expire (~30 minutes); audit events `shell.open` / `shell.attach` / `shell.close`.
- Prefer workload mode. Host shell ≈ root on the worker.
