# Logs y métricas fuera de Norix

> **Beta.** En el panel, la CLI y la API.

Norix guarda las últimas líneas de cada app, para mirarlas ahora. Un **drain** las envía todas al sitio donde tu equipo ya mira: Grafana Loki, Datadog, un servidor syslog o uno tuyo.

| Tipo | Qué envía | Para |
|---|---|---|
| `http` | Logs, como líneas JSON con firma | Un servidor tuyo, o un servicio que acepte JSON |
| `syslog` | Logs, [RFC 5424](https://datatracker.ietf.org/doc/html/rfc5424) siempre con TLS | Un SIEM, o un servidor syslog |
| `otlp` | Logs, métricas y trazas, con [OpenTelemetry](https://opentelemetry.io/docs/specs/otlp/) por HTTP | Grafana, Datadog, un OpenTelemetry Collector |

Envían los **nodos**, no el panel, así que cada uno tiene que llegar al destino. Actualiza también los agents: uno anterior no envía nada. Necesitan Docker.

## Añadir uno

Pueden hacerlo los propietarios y administradores. En el panel: **Métricas → Enviar logs fuera → Añadir destino**, o **Guardarlos fuera** en los registros de una app. Elige el tipo, su dirección y qué apps. La página de cada destino dice qué ha enviado cada nodo, qué espera y qué se ha perdido, y allí puedes pararlo o eliminarlo.

Con la CLI:

```bash
norix drains add --name grafana --kind otlp --logs --metrics \
  --address https://otlp-gateway-prod-eu-west-2.grafana.net/otlp \
  --header "Authorization=@grafana-key.txt"
norix drains ls
```

- Sin `--project`, coge todas las apps de la organización. Con `--project`, y también `--workload-id`, solo esas.
- `--header NOMBRE=@FICHERO` lee el valor de un fichero, para que la clave no se quede en el historial de tu terminal. Norix guarda la dirección y las cabeceras cifradas, y no las vuelve a enseñar.
- Empieza con lo que las apps escriben desde un minuto antes, más o menos. Un nodo tarda hasta un minuto en conocer un drain nuevo.
- Parar un destino, o eliminarlo, borra también lo que esperaba por él en los nodos.
- `norix drains ls` dice qué ha enviado cada nodo, qué se ha perdido, qué espera y el último problema.

Con la API: `MetricsService.ListLogDrains`, `SaveLogDrain` y `DeleteLogDrain`. Los cambios quedan en la auditoría.

## Si el destino no responde

**Las apps nunca lo esperan.** Cada nodo guarda en su disco lo que no ha podido enviar, y lo intenta otra vez: a los 5 segundos, y después con menos frecuencia, hasta cada 5 minutos.

- Todos los drains de un nodo comparten 100 MB. Cámbialo con `NORIX_LOG_DRAIN_BUFFER_MB` en los ajustes del agent. Cuando no queda sitio, se van las líneas más antiguas, y `norix drains ls` las cuenta como perdidas.
- Si no llega nada durante 15 minutos, Norix envía el aviso `export.late` ([avisos](./ops.md#avisos)).
- Una línea puede llegar dos veces, si se perdió la respuesta del destino. Con `http`, la cabecera `X-Norix-Delivery` es la misma en las dos.
- Si el destino responde `400`, `413` o `422`, no quiere esas líneas, y no se intenta otra vez.
- Syslog no tiene respuesta. Lo que iba de camino cuando se corta una conexión se puede perder sin que se cuente.
- Si se elimina un contenedor, sus últimas líneas solo van si el nodo las leyó antes: lee cada 5 segundos.
- Docker corta una línea cada 16 KiB, y cada parte va como una línea. De una de más de 2 MB no va el final, y cuenta como descartada.

## `http`: comprueba la firma

Cada entrega es un `POST` con un objeto JSON en cada línea: `time`, `message`, `stream`, `app`, `app_id`, `instance`, `project`, `project_id`, `environment`, `organization_id` y `node`.

`norix drains add` enseña la clave de la firma **una sola vez**. La cabecera es `X-Norix-Signature: t=<segundos>,v1=<firma>`, y la firma es el HMAC-SHA256 de `<segundos>.<cuerpo>`:

```python
import hashlib, hmac, time

def is_from_norix(key: str, header: str, body: bytes) -> bool:
    stamp, given = (part.split("=", 1)[1] for part in header.split(","))
    good = hmac.new(key.encode(), stamp.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(good, given) and abs(time.time() - int(stamp)) < 300
```

## Ejemplos

**Un OpenTelemetry Collector**, que puede enviarlos a casi cualquier sitio:

```bash
norix drains add --name collector --kind otlp --logs --metrics --address https://otel.example.com:4318
```

**Tu propio Grafana Loki**, 3.0 o posterior:

```bash
norix drains add --name loki --kind otlp --address https://loki.example.com/otlp --header "X-Scope-OrgID=norix"
```

**Datadog** (la dirección depende de tu región):

```bash
norix drains add --name datadog --kind otlp --address https://http-intake.logs.datadoghq.eu/api/v2/otlp --header "dd-api-key=@datadog-key.txt"
```

**Un servidor syslog**. Su certificado tiene que ser de una autoridad pública:

```bash
norix drains add --name siem --kind syslog --address logs.example.com:6514
```

El Collector se prueba en CI. Loki, Grafana Cloud y Datadog están escritos a partir de su documentación, y nadie los ha probado con una cuenta real.

## Métricas y trazas

`--metrics` envía, cada minuto y para cada copia de una app, `container.cpu.time`, `container.memory.usage` y `container.network.io`.

`--traces` es distinto: **tu app envía sus propias trazas**, porque solo la app sabe lo que hace. Necesita `--project`. En su siguiente despliegue, cada app del proyecto recibe las variables que leen las librerías de OpenTelemetry (`OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` y sus cabeceras). Así que **quien puede ver las variables de esas apps puede ver la clave del destino**. Si la app ya tiene una variable `OTEL_EXPORTER_OTLP_…`, Norix no añade nada.

## Lo que escriben los sandboxes

Norix no guarda lo que escriben los comandos en los [sandboxes](./sandboxes.md). Un drain puede enviarlo: elige **Lo que escriben los comandos en los sandboxes**, o usa `--sandboxes`. Está apagado por defecto.

```bash
norix drains add --name sandboxes --kind otlp --sandboxes --address https://otel.example.com:4318
```

- Envía la salida de los comandos que ejecutan las personas, los programas y los asistentes, también [en segundo plano](./sandboxes.md#programas-en-segundo-plano). **Si un comando escribe una contraseña, también va.**
- Con `--project`, solo los sandboxes de ese proyecto. No puede ser de una sola app.
- Con `http`, cada línea tiene `sandbox` y `sandbox_id` en lugar de `app` y `app_id`. Con `otlp`, `norix.sandbox.id`. `instance` es distinto para cada comando.
- Un nodo acepta hasta 2 MB de salida cada 5 segundos entre todos sus sandboxes, y menos si las líneas son cortas. El resto cuenta como perdido. Un drain solo para los sandboxes no les deja ocupar el sitio de los logs de tus apps.
- Cuando el agent se reinicia, los programas que ya estaban en marcha dejan de enviar.

## Lo que hacen los sandboxes, como trazas

`--sandbox-traces`, o **Lo que hacen los sandboxes, como trazas** en el panel, envía cada comando, cada petición a un modelo con sus tokens y cada sitio al que fue un sandbox. Solo con `otlp`. Mira [las trazas de un asistente](./agent-tracing.md).

## Adónde puede enviar

Un drain no puede llegar al propio servidor, a redes privadas ni a los metadatos de un proveedor de nube. El nodo lo comprueba en cada entrega, y no sigue redirecciones. Si tu destino está en una red privada, quien lleva el panel añade su nombre o su rango a `NORIX_GIT_SSRF_ALLOWLIST` en los ajustes del panel. Es la misma lista que para los repositorios y los webhooks.

## Lo que no va

- Las terminales de un [sandbox](./sandboxes.md), los archivos que copias, y los sandboxes que están [en el servidor del panel](./sandboxes.md#sin-un-nodo-en-el-servidor-del-panel).
- La salida de las [tareas programadas](./cron-jobs.md), las compilaciones y las bases de datos.
- Los logs del propio Norix. Para saber quién hizo qué, mira la auditoría.
