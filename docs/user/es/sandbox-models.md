# Modelos para los sandboxes

**English:** [../sandbox-models.md](../sandbox-models.md)

Un agente en un [sandbox](./sandboxes.md) necesita un modelo, y un modelo cuesta dinero. Conecta el modelo a Norix una vez, y los sandboxes lo usan **sin tener su clave**. Norix cuenta los tokens que dice el proveedor y, cuando se acaba un presupuesto, la siguiente petición no sale. **Beta**: está probado en la CI con un proveedor de prueba, y todavía no con uno de verdad.

Un token es un trozo de palabra. Es lo que cuentan los proveedores.

Está apagado hasta que conectas un modelo.

## Conectar un modelo

Solo puede hacerlo un propietario o un administrador. Toda la organización puede ver lo que gastan los modelos.

En el panel: **Sandboxes → Modelos → Conectar un modelo**. Elige de quién es, pega la clave y deja el límite de cada día, o escribe otro. Después, la página del modelo dice si el proveedor aceptó la clave.

Con la CLI:

```bash
export ANTHROPIC_API_KEY=…                # en tu terminal: no está en el comando
norix sandbox model connect --provider anthropic --key ANTHROPIC_API_KEY
norix sandbox model ls
```

`--provider` es `anthropic`, `openai`, o `compatible` para cualquiera con la API de OpenAI:

```bash
norix sandbox model connect --provider compatible --name oficina --address http://192.168.1.20:11434/v1
norix sandbox model connect --provider compatible --address https://openrouter.ai/api/v1 --key OPENROUTER_API_KEY
```

- La clave se guarda cifrada en el panel, y Norix no la vuelve a enseñar. Norix pregunta al proveedor si vale. Si el panel no puede preguntar, el estado se queda en `checking`, y lo decide la primera petición de un sandbox.
- En una red privada, una dirección IPv4 con su puerto. Tiene que llegar el nodo, y el panel no hace falta. Nunca el propio nodo ni el panel. En cualquier otro sitio, solo `https://`.
- **Todo el equipo puede usar 2 millones de tokens al día**, si no dices otro número con `--daily-tokens`, o `--no-budget`.
- `--per-minute 60` limita también las peticiones, para todos los sandboxes juntos.

| Estado | Qué significa |
|---|---|
| `checking` | Todavía no se sabe si la clave vale |
| `works` | La última respuesta fue buena |
| `low` | Un presupuesto pasa del 80 % |
| `used_up` | Se acabó el presupuesto de todo el equipo |
| `key_refused` | El proveedor no acepta la clave: `norix sandbox model change --model Anthropic --key NEW_KEY` |

## Usarlo

En el panel: **Nuevo sandbox → Un agente de programación**, y elige el modelo. Si no hay ninguno, se conecta en ese mismo formulario y se queda en **Modelos**. Para un sandbox sin agente, usa la CLI:

```bash
norix sandbox create --project <project-id> --name helper --agent aider --model Anthropic --ttl 86400
norix sandbox shell --id helper
```

O sin agente: `norix sandbox create --project <project-id> --name lab --model Anthropic`.

Dentro, el modelo está en `http://model.norix:4180`. Las variables que lee la mayoría de programas ya están puestas: `ANTHROPIC_BASE_URL`, o `OPENAI_BASE_URL` y `OPENAI_API_BASE`. También hay una clave que dice `norix`, porque muchos programas no arrancan sin una. No es la de verdad. La de verdad la pone el nodo cuando sale la petición.

Con un proveedor `compatible`, dile al agente el nombre del modelo como él lo espera: en Aider, `--env AIDER_MODEL=openai/<nombre>`.

Pasan estas peticiones y ninguna más: con la clave, el resto de la API podría gastar sin límite.

| Proveedor | Se cuentan | Gratis |
|---|---|---|
| `anthropic` | `POST /v1/messages` | `POST /v1/messages/count_tokens`, `GET /v1/models` |
| `openai` y `compatible` | `POST /v1/chat/completions`, `/v1/completions`, `/v1/responses` y `/v1/embeddings` | `GET /v1/models` |

Funciona con cualquier regla de internet, también `deny`: el sandbox no necesita llegar al proveedor. Las peticiones están en sus [destinos](./sandboxes.md#qué-ha-pasado-y-cuánto-usa), y cuentan como uso, así que un sandbox que se para sin uso no se para en mitad de su trabajo.

## Presupuestos

En el panel, en la página del modelo: **Nuevo presupuesto**, para todo el equipo, un proyecto o cada sandbox. Cuando se acaba uno, también lo dice la página del sandbox, con **Subir el presupuesto**. Con la CLI:

```bash
norix sandbox model budget --model Anthropic --tokens 5000000                      # todo el equipo, cada día
norix sandbox model budget --model Anthropic --for sandbox --tokens 500000         # cada sandbox, cada día
norix sandbox model budget --model Anthropic --for project --project <project-id> --period month --tokens 50000000
norix sandbox model budget --model Anthropic --for sandbox --remove
```

- Puede haber varios, y vale el primero que se acabe. Cada uno empieza otra vez con el día, la semana (el lunes) o el mes, en UTC.
- **La respuesta que está llegando nunca se corta.** La siguiente petición recibe un error `429` que dice qué presupuesto es y cuándo empieza otra vez. Los archivos y los programas del sandbox siguen como están. Con más presupuesto, se abre al momento.
- Todos los tokens cuentan igual: los enviados, los repetidos (la caché del proveedor) y los recibidos.
- **Muchas peticiones a la vez** no pasan un presupuesto sin límite. Mientras se contesta una, Norix guarda lo máximo que puede usar: el límite de su respuesta (`max_tokens`; 32.000 cuando no lo dice) y un cuarto de sus bytes. Cuando eso no cabe, la siguiente espera con un `429` y `Retry-After`. Así, un presupuesto se pasa como mucho por una petición.
- **Cuando el proveedor no dice lo que usó una petición**, por ejemplo si un programa se va a la mitad, Norix la cuenta aparte como no sabida. Nunca es un cero: los presupuestos cuentan una estimación.

### En dólares

Norix no tiene ninguna lista de precios: escribe lo que pagas, por cada millón de tokens: en **Precios → Nuevo precio**, o con la CLI, en el orden enviado / repetido / recibido.

```bash
norix sandbox model prices --model Anthropic --set my-model=3/0.3/15
norix sandbox model budget --model Anthropic --usd 50 --period month
```

- El nombre es el que usan tus programas en sus peticiones. Con un presupuesto en dólares, **un modelo sin precio no funciona**: su gasto sería un cero.
- Lo que se usó antes del precio no tiene coste, y un precio nuevo no cambia el coste antiguo.
- Es una estimación, y lo que vale es la factura del proveedor. Lo que un proveedor cobra de otra forma no está aquí: escribir en su caché, las búsquedas en la web o un servicio más rápido.

## Qué se usó

La página del modelo tiene los tokens de los últimos 14 días, también en una tabla, y quién los gastó: por sandbox, proyecto o modelo. Con la CLI:

```bash
norix sandbox model usage --days 14                          # por día
norix sandbox model usage --model Anthropic --by sandbox     # también project, o model
```

Un sandbox borrado sigue ahí. Los números se guardan 400 días. `/metrics` tiene `norix_sandbox_model_tokens_total` y `norix_sandbox_model_requests_total`.

## Problemas

| Lo que ve el programa | Por qué, y qué hacer |
|---|---|
| `429 … the budget of this model is used up` | Dice cuál y hasta cuándo. Un administrador puede darle más |
| `429 … the requests that are being answered now` | Demasiadas a la vez para lo que queda. Los programas lo intentan otra vez solos |
| `403 … has no price in Norix` | Hay un presupuesto en dólares: escribe el precio de ese modelo |
| `403 … somebody disconnected the model` | Crea un sandbox con otro modelo. Los archivos de este siguen ahí |
| `404 … Norix does not pass` | Esa parte de la API no se cuenta, así que está cerrada |
| `502 … refused the key` | Cambia la clave |
| `503 … the panel does not answer` | Sin el panel nadie puede decir si queda presupuesto, así que no sale nada. Los programas lo intentan otra vez |
| `no node can use a model for a sandbox` | Actualiza los agentes, en **Nodos** |

## Qué no hace

- Quien está dentro del sandbox puede usar el modelo mientras quede presupuesto. Norix no lee ni guarda lo que le escribe al modelo.
- Una copia de un sandbox con `fork` conserva su modelo, y cada una tiene su propio presupuesto de sandbox. Un sandbox nuevo desde una copia guardada o una plantilla necesita `--model`.
- Una petición en segundo plano de OpenAI (`background`) se rechaza: nadie podría contarla.
