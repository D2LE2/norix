# Servidores MCP en un sandbox

**English:** [hosted-mcp-servers.md](../hosted-mcp-servers.md)

Un servidor MCP da herramientas a un asistente: leer archivos, abrir páginas web. Muchos son programas de otras personas, con tus datos a mano. Norix los ejecuta en un [sandbox](./sandboxes.md), donde solo llegan a lo que permites, y te da una dirección con un token.

Está en **Beta**. Su página en el panel llega después; ahora está en la CLI y la API. No es el servidor del propio Norix, que [gestiona tus apps](./mcp.md).

## Empezar uno

```bash
norix sandbox kit ls
norix sandbox kit prepare mcp-files --project ID_PROYECTO      # una vez por proyecto
norix sandbox create --project ID_PROYECTO --name notas --template mcp-files --ttl 86400
norix sandbox kit open --id notas
```

La última orden escribe la dirección y el token. En tu asistente, añade un servidor con transporte **HTTP** (streamable), esa dirección y la cabecera `Authorization: Bearer TOKEN`. Por ejemplo:

```bash
claude mcp add --transport http notas DIRECCION --header "Authorization: Bearer TOKEN"
```

| Kit | Sus herramientas |
|---|---|
| `mcp-files` | Leer y escribir los archivos de `/root/files` del sandbox |
| `mcp-fetch` | Leer páginas web como texto. Permite cada sitio: `--allow docs.python.org` |
| `mcp-memory` | Apuntar lo que el asistente tiene que recordar, mientras vive el sandbox |

Son los del [proyecto de MCP](https://github.com/modelcontextprotocol/servers), con una versión fija, y tu servidor los descarga de npm o de PyPI.

## Uno tuyo, o de otra persona

Casi todos son una orden que habla por su entrada estándar. Ponla en una plantilla y di cuál es:

```bash
norix sandbox kit prepare mcp-files --project ID_PROYECTO --name mcp-tiempo --run "npm install -g un-servidor-del-tiempo@1.2.3"
norix sandbox create --project ID_PROYECTO --name tiempo --template mcp-tiempo \
  --env NORIX_MCP_COMMAND=un-servidor-del-tiempo --allow api.tiempo.example --secret CLAVE_TIEMPO
```

`mcp-files` tiene Node, y `mcp-fetch` tiene Python y `pip`. Escribe una versión y no `latest`, para que nadie cambie el programa sin que lo sepas.

Si solo necesita su clave para llamar a una dirección, no se la des: con `--credential`, [el nodo la pone](./sandboxes.md#claves-que-el-sandbox-nunca-tiene) y el programa nunca la ve.

## Quién puede usarlo

- Sin el token, o con otro, contesta `401`. `kit open` otra vez hace uno nuevo, y el de antes deja de funcionar. `norix sandbox kit close --id notas` no deja ninguno.
- El token es solo para ese servidor: no abre el panel ni el resto del sandbox.
- Una página web no puede llamarlo, y lo que contesta nunca se abre como una página.
- Lo que dice el servidor viene de un programa que nadie revisó. Un asistente debería tomarlo como datos, y preguntarte antes de algo importante.

## Cuánto vive

Lo mismo que su sandbox: una hora si no lo dices, y como mucho 7 días. `norix sandbox extend` le da más. Ponlo en la [sesión](./sandboxes.md#sandboxes-que-trabajan-juntos) de un agente con `--in`, y termina con ella; los demás sandboxes de la sesión llegan a él en `http://NOMBRE.session:8000/mcp`, sin token.

Con `--idle 900` se para cuando nadie lo usa, y entonces hay que arrancarlo a mano.

En la API: `ListSandboxKits`, `kit` en `BuildSandboxTemplate`, `OpenSandboxKit` y `CloseSandboxKit` ([referencia](../../reference/sandbox-api.md)). Quien lleva el panel puede añadir kits en `NORIX_SANDBOX_KITS_DIR`, una carpeta con archivos como [los de Norix](https://github.com/D2LE2/norix/tree/main/control-plane/internal/sandboxkits/kits).

Se probó en la CI con los servidores de verdad y un cliente que sigue la especificación, y no con cada asistente.
