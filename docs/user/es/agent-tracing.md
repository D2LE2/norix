# Las trazas de un asistente

**English:** [../agent-tracing.md](../agent-tracing.md)

Mira qué hizo un asistente, o cualquier programa, en su [sandbox](./sandboxes.md): cada comando, cada petición a su modelo y cada sitio al que fue, en orden y con su tiempo. Norix lo envía con OpenTelemetry al sitio que elijas, como Jaeger, Grafana Tempo o un OpenTelemetry Collector, y no guarda nada.

Está en **Beta**, y apagado hasta que añades un destino que lo pida. Actualiza también los agents.

## Empezar

1. Ten un sitio que reciba trazas con OTLP sobre HTTP. Para probarlo, Jaeger es un comando en un servidor al que lleguen tus nodos:

   ```bash
   docker run -d --name jaeger -p 16686:16686 -p 4318:4318 jaegertracing/jaeger:2.11.0
   ```

   No tiene contraseña: no dejes esos puertos abiertos a internet.
2. En el panel, abre **Métricas → Enviar logs fuera → Añadir destino**, elige OpenTelemetry, escribe la dirección, como `http://10.0.0.5:4318`, y marca **Lo que hacen los sandboxes, como trazas**.
3. Usa un sandbox. En menos de un minuto su traza está ahí: busca el servicio con el nombre del sandbox.

Si el destino está en una red privada, quien lleva el panel lo permite antes: mira [adónde puede enviar](./log-drains.md#adónde-puede-enviar).

Con la CLI:

```bash
norix drains add --name jaeger --kind otlp --sandbox-traces --address https://otel.example.com:4318
```

Con `--project`, solo los sandboxes de ese proyecto. En la API es `sandbox_traces` en `MetricsService.SaveLogDrain`. El mismo destino también puede recibir [lo que escriben los comandos](./log-drains.md#lo-que-escriben-los-sandboxes).

## Qué tiene una traza

| Span | Cuándo | Qué dice |
|---|---|---|
| `sandbox` | El primero de cada sandbox | Lo que no tiene otra traza cuelga de él |
| `sandbox.exec` | Un comando o un terminal | Su programa, su código de salida y si se pasó de tiempo |
| `chat <modelo>`, `embeddings <modelo>` | Una petición a [su modelo](./sandbox-models.md) | Los tokens, con los [nombres de OpenTelemetry para IA](https://opentelemetry.io/docs/specs/semconv/gen-ai/) |
| `egress.request` | Fue a un sitio, o las reglas no le dejaron | El sitio, y si estaba permitido |
| `sandbox.approval` | [Preguntó a una persona](./sandbox-approvals.md) | Para qué, y la respuesta. La pregunta sobre un comando de la API solo está en la auditoría |
| `sandbox.checkpoint` | Una [copia](./sandboxes.md#copias) | La copia, y si tiene la memoria |

**Lo que no va:** los argumentos de un comando, lo que escribe, las preguntas y las respuestas del modelo, las direcciones dentro de un sitio y las claves. Cuando nadie sabe cuántos tokens usó una petición, `norix.usage.known` es `false`, y no hay número.

## En la traza de tu programa

Si tu programa ya tiene una traza, sus sandboxes pueden ser parte de ella. Envía la cabecera [`traceparent`](https://www.w3.org/TR/trace-context/) con la petición que ejecuta el comando. Las librerías de OpenTelemetry para HTTP lo hacen solas:

```bash
curl https://norix.example.com/api/v1.SandboxService/ExecSandbox \
  -H "Authorization: Bearer $NORIX_TOKEN" -H "Content-Type: application/json" \
  -H "traceparent: 00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01" \
  -d '{"id":"SANDBOX_ID","command":["python","agent.py"]}'
```

La variable `TRACEPARENT` del comando hace lo mismo, también con la CLI:

```bash
norix sandbox exec --id SANDBOX_ID --env TRACEPARENT=00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01 -- python agent.py
```

Cada comando recibe su propio `TRACEPARENT`. Si el programa de dentro lo usa, y lo envía en sus peticiones al modelo, cada petición cuelga del paso que la hizo.

## Límites

- El nodo mira las conexiones cada pocos segundos. Varias al mismo sitio son un solo span, con cuántas hubo. Si dos comandos iban a la vez, el span cuelga de lo que tienen en común, porque nadie sabe de cuál fue.
- El programa de dentro puede escribir cualquier `traceparent` en sus peticiones. Así que elige dónde van sus propios spans, y no lo que dicen.
- Todos los sandboxes de un nodo comparten 2 MB cada 5 segundos, junto con lo que escriben sus comandos. El resto cuenta como perdido en `norix drains ls`.
- Los comandos que estaban en marcha cuando el agent se reinicia no tienen span.
- Los sandboxes [en el servidor del panel](./sandboxes.md#sin-un-nodo-en-el-servidor-del-panel) no envían nada.
- Jaeger 2.11 se probó a mano con una traza entera. Los otros destinos no se han probado.
