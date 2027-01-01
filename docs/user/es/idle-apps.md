# Apps que se apagan sin visitas

Una app que nadie visita puede apagarse, y encenderse con la siguiente visita. Mientras duerme no gasta memoria ni procesador. Funciona con cualquier app en un contenedor, en cualquier lenguaje. English: [../idle-apps.md](../idle-apps.md).

**Está en beta, y desactivado por defecto.** Ninguna app cambia al actualizar. Se ha probado en la CI con Docker y Caddy, y todavía no en servidores reales.

## Activarlo

En la app, **Ajustes → Cuando nadie la visita**: elige **Apagarla, y encenderla con la siguiente visita**, y tras cuánto tiempo. Basta con **Guardar**, no hay que desplegar. Si la app no puede usarlo, el mismo sitio dice por qué.

La app está entonces **En ejecución**, **Dormida** o **Despertando**, en su página y en la lista del proyecto. Dormida no es un problema: no avisa a nadie. Su resumen tiene la última visita, cuántas veces ha despertado hoy y lo que tardó la última, y **Encender ahora**. La terminal funciona dentro de la app, así que no se abre mientras duerme.

Con la CLI:

```bash
norix idle on --workload-id APP_ID --after 15m   # de 1m a 24h; otra vez, para cambiar el tiempo
norix idle wake --workload-id APP_ID             # encenderla ahora, sin una visita
norix idle off --workload-id APP_ID              # siempre en marcha, como antes
```

En la API, `SetWorkloadIdle` con `workloadId` y `seconds` (0 es siempre en marcha), y `WakeWorkload`. En Terraform, `idle_seconds` de `norix_workload`. Un [asistente](./mcp.md) tiene `norix_idle`. Activarlo o desactivarlo cambia el contenedor como un despliegue: el nuevo está listo antes de que se vaya el anterior. Cambiar el tiempo no lo hace.

`norix workloads` dice `asleep` en `status`, y en `idle` la última visita, cuántas veces ha despertado hoy y lo que tardó la última. El día es el de UTC.

**No lo uses en una app que trabaja sin que nadie entre**, por ejemplo una que envía correos o revisa algo cada hora: nadie la encendería. Norix no puede saberlo. Para un trabajo a una hora, usa una [tarea programada](./cron-jobs.md): se ejecuta también mientras su app duerme.

## Qué ocurre

```mermaid
sequenceDiagram
    participant V as Visitante
    participant C as Caddy
    participant A as Agent
    participant App
    Note over App: dormida: sin memoria
    V->>C: https://app.example.com
    C->>A: el puerto de la app
    A->>App: la arranca, una vez
    App-->>A: pasa su comprobación de salud
    A->>App: la misma conexión
    App-->>V: su respuesta
```

- **La primera visita espera**, y recibe la respuesta de la app. Casi toda la espera es lo que tarda la app en arrancar. Muchas visitas a la vez la arrancan una sola vez.
- **Una conexión abierta es una visita**: un WebSocket o una descarga larga mantienen la app encendida. Caddy guarda una conexión sin usar dos minutos como mucho, así que una app con dominio puede apagarse dos minutos más tarde de lo que dijiste.
- **Qué no es una visita:** las comprobaciones de salud de Norix, y quien se conecta al puerto y no dice nada.
- **Funciona también con el panel apagado**, y después de reiniciar el agent o el servidor.
- **Una app que paraste tú no se enciende con una visita.** Solo las que durmió Norix.

## Si no despierta

Una visita espera hasta 60 segundos. Si la app termina, o no pasa su comprobación de salud en ese tiempo, el visitante ve una página sencilla con el código `503` y `Retry-After: 60`, sin detalles. La app dice **No despierta** (`failed` en la API), con el motivo, **Intentar otra vez** y sus registros; también sale en **Inicio**. El aviso `wake.failed` llega a tus [notificaciones](./ops.md). Norix lo intenta otra vez con una visita, 30 segundos después o más. Una app que solo necesita más tiempo sigue arrancando, hasta 10 minutos, para las siguientes visitas.

Mira los registros de la app, arréglala y despliégala. Una app que siempre necesita más de un minuto debería estar siempre en marcha.

## Qué apps pueden usarlo

Solo una app en un contenedor, con una réplica y sin volúmenes. Norix rechaza las demás, y dice por qué:

| Por qué no | Qué puedes hacer |
|---|---|
| Tiene un volumen | Guardar los datos en una [base de datos](./databases.md) o fuera |
| Tiene más de una réplica | Usar una |
| Es parte de un archivo Compose | Sus servicios dependen unos de otros |
| Está en una micro-VM o en Wasm | Solo contenedores |
| Su nodo tiene un agent anterior | [Actualízalo](./nodes-agents.md). Hasta entonces, la app está siempre en marcha |

Con la opción activa, Norix también rechaza un volumen o más réplicas, y el [autoscaler](./autoscaler.md) deja la app como está. Necesita Docker; con nerdctl el nodo no lo ofrece.

## Qué conviene saber

- El tráfico de estas apps pasa por el agent. Cuando el agent se reinicia, como al actualizarlo, se cortan sus conexiones abiertas, y las nuevas esperan alrededor de un segundo.
- La app recibe sus visitas desde el propio servidor. Detrás de Caddy no cambia nada: la dirección del visitante está en `X-Forwarded-For`. Quien entra por el puerto de la app, y no por su dominio, no aparece con su dirección.
- **Con un cortafuegos como `ufw`**, el puerto de la app necesita una regla para llegar desde fuera: los puertos de Docker se saltan el cortafuegos, y este no. Un dominio funciona sin ella.
- Otra app que la llame por el nombre de su contenedor no la despierta. Usa su dominio.
- Cualquiera que llegue a la app puede despertarla. Nunca cuesta más que la app siempre en marcha, porque sus límites son los mismos. Cada app admite hasta 4.096 conexiones a la vez, y todas juntas 8.192 en un nodo.
- Una app con el [internet limitado](./network.md) puede llegar a estas apps por el puerto del servidor, igual que llega a los dominios de ese servidor.

El diseño, y lo que se midió: [ADR-008](../../adr/ADR-008-idle-apps.md).
