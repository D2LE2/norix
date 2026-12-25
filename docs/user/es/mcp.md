# Servidor MCP para clientes de IA (#53)

`norix-mcp` permite que Cursor, Claude Desktop y otros clientes manejen Norix: desplegar, ver el estado y los logs, volver a una versión anterior y escalar. Usa el [Model Context Protocol](https://modelcontextprotocol.io/) y un **token de acceso personal**.

## Requisitos

1. Un control plane al que llegues (`curl -s http://127.0.0.1:8080/healthz`).
2. Un token de **Equipo y acceso → Tokens de acceso personal** (`norix_pat_…`): consulta [Acceso y equipos](./access.md).
3. El programa `norix-mcp`: `norix-mcp-linux-amd64` o `arm64` en las versiones posteriores a la 1.0.0-beta.5, o compílalo con `cd mcp && cargo build --release` → `mcp/target/release/norix-mcp`.

## Variables

| Variable | Significado |
|---|---|
| `NORIX_TOKEN` | El token (o `~/.norix/token`, que crea `norix login`) |
| `NORIX_API` / `NORIX_URL` | Dirección del control plane (por defecto `http://127.0.0.1:8080`) |

## Herramientas

| Herramienta | Llamada de la API |
|---|---|
| `norix_deploy` | `CreateWorkload` + `Deploy`; con `workload_id` e `image`, `UpdateWorkload` + `Deploy` |
| `norix_status` | `ListWorkloads` (filtra por id) |
| `norix_logs` | `GetWorkloadLogs` |
| `norix_rollback` | `RollbackWorkload` |
| `norix_scale` | `UpdateWorkload` (`replicaCount`) |

**No** hay ninguna herramienta que muestre las variables: los secretos no llegan al modelo.

## Cursor (`mcp.json`)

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

Pide, por ejemplo: «estado de la aplicación `<uuid>` del proyecto `<uuid>`» o «sube esa aplicación a 2 réplicas».

## Seguridad

- Un token tiene todos los permisos de su usuario. Para un cliente que no deba cambiar mucho, crea un usuario con el rol member.
- Usa tokens de poca duración y revócalos después de una demo.
- Ejecuta el servidor MCP en tu máquina. No lo publiques en la red.
- El modelo puede hacer cambios: trata esa conversación como una terminal con acceso a producción.

## Compilar y probar

```bash
cd mcp
cargo test
cargo build --release
```
