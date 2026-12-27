# MCP server for AI clients (#53)

`norix-mcp` exposes deploy / status / logs / going back to a version / scale as [Model Context Protocol](https://modelcontextprotocol.io/) tools so Cursor, Claude Desktop, and similar clients can operate Norix with a **personal access token**.

## Prerequisites

1. Panel reachable (`curl -s http://127.0.0.1:8080/healthz`).
2. A PAT from **Team & access → My account** (`norix_pat_…`) — see [access.md](./access.md).
3. The `norix-mcp` program: `norix-mcp-linux-amd64` or `arm64` in the releases, from 1.0.0-rc.1, or build it with `cd mcp && cargo build --release` → `mcp/target/release/norix-mcp`.

## Environment

| Var | Meaning |
|---|---|
| `NORIX_TOKEN` | PAT (or use `~/.norix/token` from `norix login`) |
| `NORIX_API` / `NORIX_URL` | Panel base URL (default `http://127.0.0.1:8080`) |

## Tools

| Tool | Connect RPC |
|---|---|
| `norix_deploy` | `CreateWorkload` + `Deploy`; with `workload_id` and `image`, `UpdateWorkload` + `Deploy` |
| `norix_status` | `ListWorkloads` (filter by id) |
| `norix_logs` | `GetWorkloadLogs` |
| `norix_rollback` | `RollbackWorkload` |
| `norix_scale` | `UpdateWorkload` (`replicaCount`) |

There is **no** env-reveal tool (secrets stay out of the model context).

## Cursor (`mcp.json`)

```json
{
  "mcpServers": {
    "norix": {
      "command": "/absolute/path/to/norix/mcp/target/release/norix-mcp",
      "env": {
        "NORIX_API": "http://127.0.0.1:8080",
        "NORIX_TOKEN": "norix_pat_…"
      }
    }
  }
}
```

Ask the agent: “status of app `<uuid>` in project `<uuid>`” or “scale that app to 2 replicas”.

## Security notes

- Start with a token that can **only look**: `norix_status` and `norix_logs` work, and the panel rejects the other three tools. Give it **The same as you** only if the assistant must deploy, scale or go back to a version.
- Prefer short-lived / revocable PATs; rotate after demos.
- Run stdio MCP locally — do not expose the binary as an open network service without additional auth.
- The model can call mutating tools; treat chat sessions like ops shell access.

## Build / test

```bash
cd mcp
cargo test
cargo build --release
```

Spanish: [es/mcp.md](./es/mcp.md).
