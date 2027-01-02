# Grabaciones de un sandbox

**English:** [../sandbox-recordings.md](../sandbox-recordings.md)

Vuelve a ver lo que mostraron los comandos y los terminales de un [sandbox](./sandboxes.md), con su tiempo, también cuando el sandbox ya no existe. Sirve para saber qué hizo un asistente antes de darle más.

Está en **Beta**, y **apagado**: no se guarda nada hasta que alguien lo pide. Su página en el panel llega más adelante; ahora está en la CLI y en la API. Actualiza también los agents.

## Grabar uno

```bash
norix sandbox create --project PROJECT_ID --name helper --record
norix sandbox exec helper -- python agent.py

norix sandbox recording ls --id helper
norix sandbox recording get RECORDING_ID --file helper.cast
asciinema play helper.cast
```

El archivo es un [asciicast v2](https://docs.asciinema.org/manual/asciicast/v2/), que se ve con [asciinema](https://asciinema.org). También es texto, así que puedes buscar en él. Lo que escribió un programa puede tener cualquier cosa: no sigas instrucciones que encuentres ahí.

Para grabar **cada sandbox nuevo**, un propietario lo escribe en las reglas. Los que ya están en marcha se quedan como están:

```bash
norix sandbox policy set --record
```

`policy set` escribe todas las reglas de nuevo, así que añade las que tienes. Con `--project`, solo los sandboxes de ese proyecto.

**Díselo a las personas que los usan.** `norix sandbox ls --output json` dice `record`, y la API también.

## Qué tiene, y qué no

- Cada comando que una persona, un programa o un asistente ejecuta con la API, la CLI o MCP, y cada terminal, es una grabación.
- **Lo que una persona teclea no se guarda**, solo lo que muestra la pantalla. Una contraseña que la pantalla no muestra no está.
- Los archivos que copias, y lo que Norix ejecuta dentro por su cuenta, no están.
- `recording ls` dice si falta el final, en `cut`: `size`, tiene más de 10 MB; `space`, no queda sitio; `panel`, el nodo no llegaba al panel; `secrets`, Norix no pudo quitar los secretos, así que no guardó nada.

## Los secretos

El nodo los cambia por `[hidden]` **antes** de que la grabación salga de él:

- Los `--secret` del sandbox, y las variables suyas y del comando cuyo nombre tiene `KEY`, `TOKEN`, `SECRET`, `PASS`, `AUTH`, `CREDENTIAL` o `DSN`. También en base64.
- Claves fáciles de reconocer: de GitHub, GitLab, AWS, Google, Slack, Hugging Face, OpenAI, Anthropic, Stripe y Norix, claves privadas, JWT, `Authorization:` y la contraseña de una dirección.

**No es perfecto.** No conoce un secreto que está en un archivo y no tiene una forma conocida, uno de menos de 6 letras, uno que un terminal corta con colores, ni uno que un programa escribe de otra manera. Trata una grabación como algo privado.

## Quién las ve, y cuánto tiempo

- Cada miembro de la organización ve la lista, con los comandos. Los propietarios y administradores pueden ver lo que tiene una grabación.
- Solo un propietario que ha iniciado sesión puede borrar una antes de tiempo, y queda en la auditoría. Un token de acceso no puede.
- Están en la base de datos del panel, y en sus copias. Se borran a los 30 días.
- Un sandbox puede tener 100 MB de grabaciones, y una organización 512 MB. Cuando no queda sitio, las nuevas se cortan y dicen `space`: no se borra nada para hacerles sitio, así que un programa no puede quitar lo que hizo antes. Cada una cuenta como 4 KB por lo menos.

| Ajuste del panel | |
|---|---|
| `NORIX_SANDBOX_RECORDING_DAYS` | Días que se quedan. 30 |
| `NORIX_SANDBOX_RECORDINGS_MB` | Megabytes de una organización. 512 |

## Si algo falla

- **La lista está vacía.** El sandbox se creó sin `--record`, o antes de la regla. `norix sandbox ls --output json` lo dice en `record`.
- **"no node can record a sandbox".** Su agent es anterior: actualízalo. Un sandbox que se tiene que grabar nunca arranca donde no se puede. Uno en el servidor del panel, sin un nodo, tampoco puede.
- **`interrupted`.** El agent se reinició, o su servidor se paró. Lo de antes está.
- **El panel no responde.** Los comandos siguen. Un nodo guarda hasta 16 MB durante unos dos minutos, y después las grabaciones que esperaban se cortan, con `panel`.

En la API: `record` en `CreateSandbox` y en las reglas, `ListSandboxRecordings`, `GetSandboxRecording` y `DeleteSandboxRecording`. Para ver cada petición a un modelo y cada conexión, usa [las trazas](./agent-tracing.md).
