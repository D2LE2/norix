# Sandboxes que empiezan solos

**English:** [sandbox-triggers.md](../sandbox-triggers.md)

Un **disparador** ejecuta una orden en un [sandbox](./sandboxes.md) nuevo cada vez que llega algo: un webhook firmado, una hora o un mensaje de una cola. Cuando termina, Norix puede enviar el resultado a otro programa. Así un agente trabaja cuando hay algo que hacer, y no hay nada encendido mientras espera.

Está en **Beta**. Su página en el panel llega después; ahora está en la CLI y la API. Necesita un nodo que ejecute sandboxes.

## Un webhook

```bash
norix sandbox trigger create --project ID_PROYECTO --name incidencias --webhook --event issues \
  --template mi-agente --model claude --take TITLE=issue.title --result-url https://example.com/hecho \
  -- python3 /root/contestar.py
```

Escribe su id, su dirección y dos secretos, **que no se vuelven a mostrar**: uno firma lo que tú envías y el otro firma los resultados.

**Desde GitHub**, en **Settings → Webhooks** del repositorio: la dirección, el tipo `application/json` y el primer secreto. Gitea funciona igual.

**Desde un programa tuyo**, usa [Standard Webhooks](https://www.standardwebhooks.com/), que tiene bibliotecas para casi todos los lenguajes, o firma el contenido como hace GitHub:

```bash
body='{"issue":{"title":"No se abre"}}'
signature="$(printf %s "$body" | openssl dgst -sha256 -hmac "$SECRET" -r | cut -d' ' -f1)"
curl -H "X-Hub-Signature-256: sha256=$signature" -d "$body" https://panel.example.com/hooks/sandbox/ID_DISPARADOR
```

| Contesta | Cuándo |
|---|---|
| `202` `accepted` | Está guardado, y se ejecuta en cuanto hay sitio |
| `202` `repeated` | Esta entrega ya estuvo aquí: no se ejecuta otra vez |
| `202` `ignored` | El evento no es uno de `--event` |
| `401` | La firma no es válida, o el disparador no existe |
| `409`, `429` | Está en pausa, o esperan 100 entregas: envíala otra vez más tarde |
| `413`, `422` | Tiene más de 256 KiB, o `--take` necesita JSON y no lo es |

La dirección no es un secreto: sin la firma, no hace nada.

## Una hora

```bash
norix sandbox trigger create --project ID_PROYECTO --name manana --cron "0 9 * * 1-5" --time-zone Europe/Madrid \
  --template mi-agente -- python3 /root/resumen.py
```

Los cinco campos son los de [los trabajos programados](./cron-jobs.md). La orden tiene la hora en `NORIX_SCHEDULED_AT`. Si el panel estaba apagado, las horas que pasaron cuentan como una.

## Una cola

```bash
norix sandbox trigger create --project ID_PROYECTO --name pedidos --nats nats://cola.example.com:4222 \
  --stream PEDIDOS --subject pedidos.nuevo --nats-key NATS_KEY --at-once 5 -- python3 /root/pedido.py
```

Lee un stream de [NATS JetStream](https://docs.nats.io/nats-concepts/jetstream), desde el momento en que creas el disparador. `--nats-key` es el nombre de una variable de tu terminal con un token, `usuario:contraseña` o el contenido de un archivo `.creds`. Norix dice a la cola que tiene un mensaje solo cuando está guardado, y toma más solo mientras esperan menos de 100. Un mensaje que nunca podrá ejecutarse, como uno de más de 256 KiB, se deja fuera, y la lista lo dice.

La cola puede estar en tu red privada. No puede estar en el propio servidor del panel, salvo que quien lo lleva la escriba en `NORIX_GIT_SSRF_ALLOWLIST`.

## Qué recibe la orden

- **Lo que llegó, en su entrada estándar**, tal como llegó.
- Con `--take NOMBRE=ruta`, una variable con una parte del JSON: `issue.title`, o `commits.0.id` para el primero de una lista. Vacía si no está.
- `NORIX_DELIVERY_ID`, `NORIX_TRIGGER_ID`, `NORIX_ATTEMPT`, y `NORIX_EVENT` con el evento de GitHub.

**Norix nunca pone lo que llegó dentro de la orden**, porque cualquiera pudo escribirlo. Haz lo mismo en la tuya: en un shell, `"$TITLE"` con comillas, y nunca `eval`. Además, un texto de fuera puede convencer a un agente que lo lee de hacer otra cosa: dale solo [las direcciones](./sandboxes.md#internet) que necesita, y [pregunta antes](./sandbox-approvals.md) de lo importante.

## El resultado

Con `--result-url`, Norix envía un `POST` cuando la orden termina, o cuando no quedan intentos:

```json
{"type": "sandbox.run.ended", "timestamp": "2027-01-02T09:00:12Z",
 "data": {"trigger": "incidencias", "run_id": "…", "delivery_id": "…", "state": "succeeded", "exit_code": 0, "stdout": "…", "stderr": "", "message": ""}}
```

Va firmado como Standard Webhooks con el segundo secreto: compruébalo, e ignora un `webhook-id` que ya viste. Si tu programa no contesta con un `2xx`, Norix lo intenta 6 veces en unas cinco horas. La dirección no puede ser de una red privada, como en las [notificaciones](./ops.md#avisos).

## Ver qué pasa

```bash
norix sandbox trigger ls
norix sandbox trigger runs incidencias
norix sandbox trigger fire incidencias --input ejemplo.json    # pruébalo
norix sandbox trigger pause incidencias                        # y resume
norix sandbox trigger renew incidencias                        # secretos nuevos
```

Lo que llegó se guarda 30 días; de lo más nuevo, 500, también lo que escribió cada uno. Lo demás es como en [un lote](./sandbox-batches.md): los estados, los intentos, los archivos que se guardan, el sitio que queda libre en los nodos y el límite de toda la organización. Se ejecuta uno cada vez, salvo que digas otro número con `--at-once`.

## Conviene saber

- **La misma entrega se ejecuta una vez**, también si llega dos veces. Lo que la hace la misma es el id de Standard Webhooks, el contenido con la firma de GitHub, la hora, o su lugar en la cola. Pero si el panel se para mientras se ejecuta, por ejemplo en una actualización, empieza otra vez.
- Los sandboxes son de la persona que creó el disparador, y tienen las reglas de la organización. Si esa persona se va o ya no puede usar sandboxes, sus ejecuciones fallan y dicen por qué.
- Una organización tiene como mucho 100 disparadores. Los asistentes no pueden crearlos: siguen cuando nadie mira.

En la API: `CreateSandboxTrigger`, `ListSandboxTriggers`, `ListSandboxRuns` con `trigger_id`, `FireSandboxTrigger`, `PauseSandboxTrigger`, `RenewSandboxTriggerSecrets` y `DeleteSandboxTrigger` ([referencia](../../reference/sandbox-api.md)).

Se probó con firmas como las de GitHub y con un NATS de verdad en la CI, y no con una cuenta de GitHub.
