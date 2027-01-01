# Usar el SDK de E2B con Norix

**Madurez: Experimental.** Está apagado hasta que lo enciendas.

Si tienes un programa que usa el SDK oficial de [E2B](https://e2b.dev), puedes apuntarlo a Norix sin cambiar su código. Norix responde a la parte del protocolo de E2B que está en la tabla de abajo, y crea [sandboxes](sandboxes.md) como los demás: con los mismos límites, políticas, historial y nodo. Para un programa nuevo usa los [SDK de Norix](sandboxes.md): lo tienen todo.

## Encenderlo

1. Añade `NORIX_E2B=1` al `.env` del panel y vuelve a iniciarlo.
2. Crea un [token de acceso personal](./access.md#tokens-de-acceso-personal-pat) que pueda escribir.
3. Copia el id de un proyecto: está en la dirección de su página.
4. Pon estas variables donde corre tu programa. Las dos direcciones son la misma.

```bash
export E2B_API_KEY="norix_pat_..."
export E2B_API_URL="https://panel.example.com/e2b/<proyecto>"
export E2B_SANDBOX_URL="https://panel.example.com/e2b/<proyecto>"
```

```ts
import { Sandbox } from "e2b";

const box = await Sandbox.create();
console.log((await box.commands.run("echo hola")).stdout);
await box.kill();
```

## Qué funciona

Probado en CI con los paquetes `e2b` 2.68.0 de TypeScript y 2.68.1 de Python, tal como están publicados.

| En E2B | En Norix |
|---|---|
| `Sandbox.create` con una plantilla, `timeoutMs`, `envs`, `cpuCount`, `memoryMB`, `allowInternetAccess` | Sí. La plantilla `base` es `blank`; las demás son las de Norix, como `python`, o [las tuyas](sandboxes.md) |
| `Sandbox.connect`, `getInfo`, `list` (también por estado), `isRunning`, `setTimeout`, `kill` | Sí |
| `pause`, y `connect` después | Sí. Con sus programas, solo en una micro-VM; en los demás, con `mode: "filesystem"`. Uno en pausa se queda 7 días como mucho, y `connect` le da el tiempo que digas |
| `commands.run`, también en segundo plano, con `cwd`, `envs`, `timeoutMs`, `onStdout`, `onStderr` | Sí |
| `commands.kill` | Sí |
| `files.read`, `write`, `list`, `makeDir`, `rename`, `remove`, `exists`, `getInfo` | Sí. El dueño y el grupo de un archivo salen vacíos |
| `getHost(port)` | La dirección es correcta si el panel tiene `NORIX_SANDBOX_DOMAIN`, pero Norix nunca abre un puerto solo: ábrelo antes con `norix sandbox ports --id <sandbox> --open 3000 --access public` |
| `metadata`, `network`, `lifecycle`, `volumeMounts`, `mcp`, `iam`, secretos | No |
| `commands.list`, `commands.connect`, `sendStdin`, `pty`, `files.watchDir`, metadatos de un archivo | No |
| Instantáneas, `fork`, métricas, volúmenes y plantillas con el SDK de E2B | No: usa la [CLI o los SDK de Norix](sandboxes.md) |
| Navegador, escritorio e intérprete de código | No |

Lo que no está falla con el error `501` y un mensaje. Nunca parece que haya funcionado.

## Qué es distinto

- **Los programas corren como `root`**, y una ruta que no empieza por `/` sale de `/root`. Otro usuario se rechaza.
- **Un programa en segundo plano termina cuando tu programa se va.** En E2B sigue. Para eso usa `norix sandbox exec --background`.
- **La red está abierta**, como en E2B, salvo que digas `allowInternetAccess: false`. Un sandbox que creas con el propio Norix empieza con ella cerrada. Si tu organización tiene una [política](sandboxes.md) para la red, aquí también cuenta.
- **La clave puede hacer lo que su dueño puede hacer en Norix**, no solo sandboxes. Guárdala como una contraseña.
- Un sandbox vive 5 minutos si no dices otro tiempo, y como mucho 7 días.
