# norix-mcp

MCP (Model Context Protocol) server for the Norix control plane ([#53](https://github.com/xiron902224/norix/issues/53)).

- **Language:** Rust + official [`rmcp`](https://crates.io/crates/rmcp) SDK  
- **Transport:** stdio (Cursor / Claude Desktop)  
- **Auth:** `NORIX_TOKEN` (PAT `norix_pat_…`) or `~/.norix/token`  
- **API:** `NORIX_API` / `NORIX_URL` (default `http://127.0.0.1:8080`)

## Tools

| Tool | Action |
|---|---|
| `norix_deploy` | Create (optional) + `Deploy` image workload |
| `norix_status` | Status summary via `ListWorkloads` |
| `norix_logs` | Tail `GetWorkloadLogs` |
| `norix_rollback` | `RollbackWorkload` (previous release if no id) |
| `norix_scale` | `UpdateWorkload` replica count |

No env-reveal / secret tools.

## Build

```bash
cd mcp && cargo build --release
# binary: target/release/norix-mcp
```

## Cursor snippet

See [docs/user/mcp.md](../docs/user/mcp.md).
