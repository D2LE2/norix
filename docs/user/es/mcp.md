# Asistentes de IA (MCP)

Un asistente como Claude Code puede ver tus apps y manejarlas: «¿qué apps están caídas?», «enséñame los logs de tienda» o «sube tienda a 2 réplicas». El panel ya incluye el servidor [MCP](https://modelcontextprotocol.io/): no hay que instalar nada (#603).

## Conectar un asistente

1. Abre **Asistentes de IA** y pulsa **Conectar un asistente**.
2. Elige qué puede hacer. **Solo mirar** es lo mejor para empezar.
3. Copia lo que te da el panel. La clave se muestra una sola vez.

Hasta que conectas el primero, `/mcp` rechaza todo. Un token personal o tu sesión tampoco lo abren, y la clave de un asistente no sirve para nada más.

| Asistente | Dónde se pega |
|---|---|
| Claude Code | En tu terminal: `claude mcp add --transport http norix https://panel.example.com/mcp --header "Authorization: Bearer norix_pat_…"` |
| Cursor | Elige **Otro cliente MCP** y pega el texto en `~/.cursor/mcp.json` |
| Claude Desktop | **Ajustes → Conectores → Añadir conector personalizado**, con la dirección `https://panel.example.com/mcp` y la clave como «Authorization: Bearer». La conexión sale de la nube de Anthropic: el panel debe estar en internet, con HTTPS y en el puerto 443. Si no, usa [`norix-mcp`](#en-tu-máquina-norix-mcp) |

Hemos probado Claude Code. Los otros dos siguen su documentación.

## Qué pedirle

Debajo de la lista de asistentes, la misma página tiene preguntas listas para copiar, con los nombres de tus apps. Por ejemplo:

| Para mirar | Para cambiar algo |
|---|---|
| ¿Qué app gasta más memoria? | Vuelve a desplegar tienda |
| ¿Hay algo que no funcione? | Pon tienda en 3 réplicas |
| ¿Por qué falla tienda? | Vuelve a la versión anterior de tienda |
| Enséñame los últimos registros de tienda | Apaga tienda cuando nadie la visite |
| ¿Responden todos mis servidores? | |

Una pregunta que no tiene sentido no sale: por ejemplo, volver atrás si no hay versión anterior. Las de la derecha necesitan un asistente que pueda **Mirar y cambiar**.

## Qué puede hacer

| Herramienta | Qué hace | Solo mirar |
|---|---|---|
| `norix_list` | Apps, apps con Compose y bases de datos, con su estado, su error, y el procesador y la memoria que usa cada una ahora | Sí |
| `norix_servers` | Los servidores, y si responden | Sí |
| `norix_status` | El estado de una app, y lo que usa ahora | Sí |
| `norix_logs` | Las últimas líneas de los logs | Sí |
| `norix_deploy` | Desplegar una app; una de Git se construye otra vez | No |
| `norix_create` | Crear una app desde una imagen | No |
| `norix_rollback` | Volver a la versión anterior | No |
| `norix_scale` | Cambiar las réplicas | No |
| `norix_idle` | Apagar una app [cuando nadie la visita](./idle-apps.md), o dejarla siempre en marcha | No |
| `norix_sandboxes` | Los [sandboxes](./sandboxes.md) y cómo están | Sí |
| `norix_models` | Los [modelos](./sandbox-models.md) que puede usar un sandbox, lo que usaron este mes y sus presupuestos | Sí |
| `norix_sandbox_create`, `norix_sandbox_delete` | Crear un sandbox, sin internet si no permites una dirección, y borrarlo | No |
| `norix_sandbox_run` | Ejecutar un comando en un sandbox | No |
| `norix_sandbox_code` | Ejecutar Python o JavaScript [que conserva sus variables](./sandboxes.md#ejecutar-código-como-en-un-cuaderno), y ver sus gráficos | No |
| `norix_sandbox_read`, `norix_sandbox_write` | Leer y escribir sus archivos | No |
| `norix_sandbox_session`, `norix_sandbox_session_end` | Empezar y terminar un grupo de [sandboxes que trabajan juntos](./sandboxes.md#sandboxes-que-trabajan-juntos) | No |
| `norix_sandbox_batch`, `norix_sandbox_batch_results`, `norix_sandbox_batch_cancel` | Ejecutar una orden [con muchas entradas](./sandbox-batches.md), cada una en su sandbox | No |
| `norix_sandbox_screen`, `norix_sandbox_input` | Ver y usar [el navegador o el escritorio](./sandbox-browser.md) de un sandbox | No |
| `norix_sandbox_diff`, `norix_sandbox_pull_request` | Ver qué cambió un sandbox en [su repositorio](./sandbox-git.md), y abrir una pull request | No |
| `norix_sandbox_checkpoint` | Guardar un sandbox como está, para [volver a él](./sandboxes.md#volver-a-donde-estaba) | No |
| `norix_sandbox_checkpoints` | Lo que se guardó de un sandbox | Sí |
| `norix_sandbox_undo` | Volver un sandbox a un punto de restauración | No |

El asistente usa los nombres que ves en el panel. Si un nombre está en varios sitios, no hace nada y pregunta cuál es.

## Seguridad

- Un asistente nunca puede más que tú. Para cambiar algo, tu cuenta debe ser de propietario o administrador.
- No hay ninguna herramienta que muestre el valor de las variables. Los logs sí llegan al modelo: no escribas secretos en ellos.
- Los logs pueden llevar texto escrito por otras personas. Con **Mirar y cambiar**, revisa cada acción antes de aceptarla en tu asistente.
- Cada cambio queda en la auditoría con el nombre del asistente (`assistant.scale`, `assistant.deploy`…), también si falla.
- Un comando que un asistente ejecuta en un sandbox no alcanza tus apps ni tus servidores, solo lo que permitas. Lo que imprime sí llega al modelo.
- Usa HTTPS en el panel: sin él, la clave viaja sin cifrar.
- **Desconectar** corta el acceso al momento. Cada asistente puede hacer 120 peticiones por minuto.

## En tu máquina: `norix-mcp`

Para clientes que solo admiten programas locales. Se descarga de las releases (`norix-mcp-linux-amd64` o `arm64`) y usa un **token personal** de **Equipo y acceso → Mi cuenta**, no la clave de un asistente. Pide el id del proyecto y el de la app.

| Variable | Significado |
|---|---|
| `NORIX_TOKEN` | El token (o `~/.norix/token`, que crea `norix login`) |
| `NORIX_API` / `NORIX_URL` | Dirección del panel (por defecto `http://127.0.0.1:8080`) |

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

| Herramienta | Llamada de la API |
|---|---|
| `norix_deploy` | `CreateWorkload` + `Deploy`; con `workload_id` e `image`, `UpdateWorkload` + `Deploy` |
| `norix_status` | `ListWorkloads` (filtra por id) |
| `norix_logs` | `GetWorkloadLogs` |
| `norix_rollback` | `RollbackWorkload` |
| `norix_scale` | `UpdateWorkload` (`replicaCount`) |

**No** hay ninguna herramienta que muestre las variables: los secretos no llegan al modelo.

### Compilar y probar

```bash
cd mcp
cargo test
cargo build --release
```
