# Servidor MCP para clientes AI (#53)

> Resumen en español. La guía completa está en [inglés](../mcp.md).

`norix-mcp` expone deploy / status / logs / rollback / scale como tools del [Model Context Protocol](https://modelcontextprotocol.io/) para que Cursor u otros clientes operen Norix con un **PAT**.

## Requisitos

1. Control plane arriba (`curl -s http://127.0.0.1:8080/healthz`).
2. PAT en **Teams / Access → Personal access tokens** (`norix_pat_…`) — [access.md](../access.md) / [ES access](./access.md).
3. El programa `norix-mcp`: `norix-mcp-linux-amd64` o `arm64` en las releases posteriores a la 1.0.0-beta.5, o compílalo con `cd mcp && cargo build --release` → `mcp/target/release/norix-mcp`.

## Entorno

| Variable | Uso |
|---|---|
| `NORIX_TOKEN` | PAT (o `~/.norix/token`) |
| `NORIX_API` / `NORIX_URL` | Base del CP (default `http://127.0.0.1:8080`) |

## Tools

`norix_deploy`, `norix_status`, `norix_logs`, `norix_rollback`, `norix_scale` — mismo contrato Connect que la CLI. **Sin** revelar env/secrets.

## Cursor

```json
{
  "mcpServers": {
    "norix": {
      "command": "/ruta/absoluta/norix/mcp/target/release/norix-mcp",
      "env": {
        "NORIX_API": "http://127.0.0.1:8080",
        "NORIX_TOKEN": "norix_pat_…"
      }
    }
  }
}
```

## Seguridad

PAT revocable, stdio local, y asumir que el modelo puede mutar workloads. Guía EN: [mcp.md](../mcp.md).
