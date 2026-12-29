# Probes de liveness / readiness

Cada app puede definir probes HTTP, TCP o exec (estilo Kubernetes). Por defecto: readiness HTTP `GET /` en el puerto host; liveness desactivado.

> Una app que no es una web, como una base de datos, se queda en `unready` con el valor por defecto. Pon readiness en `tcp`.

## Comportamiento

| Probe | Si falla |
|---|---|
| **Readiness** | Status `unready`; se quitan rutas de dominio/edge hasta recuperar. El contenedor sigue arriba. |
| **Liveness** | Tras `failure_threshold` fallos seguidos, el agent cambia el contenedor por uno nuevo de la misma imagen. |

Estos campos cambian liveness:

| Campo | Por defecto | Qué significa |
|---|---|---|
| `failure_threshold` | 3 | Fallos seguidos antes de reiniciar. Un acierto pone la cuenta a cero. |
| `initial_delay_seconds` | 0 | Tiempo sin comprobar desde que el agent ve el contenedor en marcha. |
| `period_seconds` | 10 | Tiempo mínimo entre dos comprobaciones. El agent comprueba con cada aviso, así que puede ser algo más. |
| `timeout_seconds` | 3 | Tiempo para responder. Readiness también lo usa. |

La cuenta está en la memoria del agent: si el agent se reinicia, empieza de cero. Readiness no espera a un número de fallos.

Si el JSON tiene un error o un tipo que no existe, no se guarda y el panel dice por qué.

Los rolling updates (#15) reutilizan el path HTTP de readiness (o TCP si el path está vacío).

## Configurar (UI)

App → **Ajustes** → **Cómo se comprueba que funciona**: abrir una página, conectar al puerto o no comprobar. Para otra cosa, como un comando, una comprobación liveness u otros tiempos, elige **Avanzado (JSON)**. Ejemplo:

```json
{
  "readiness": { "type": "http", "path": "/healthz", "period_seconds": 10, "timeout_seconds": 3, "failure_threshold": 3 },
  "liveness": { "type": "tcp", "port": 0, "period_seconds": 15 }
}
```

`port: 0` = puerto host de la app.

## Estado

La API da `ready` y el último `probe_status_json` del agent.
