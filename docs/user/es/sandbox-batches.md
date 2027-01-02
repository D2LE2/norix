# El mismo trabajo muchas veces

**English:** [sandbox-batches.md](../sandbox-batches.md)

Un **lote** ejecuta una orden muchas veces, cada vez en su propio [sandbox](./sandboxes.md) y con su propia entrada: la evaluación de un agente, pruebas con muchos casos, archivos que convertir. Dices cuántas van a la vez y recibes el resultado de cada una.

Está en **Beta**. Su página en el panel llega después; ahora está en la CLI, la API, los SDK y [los asistentes](./mcp.md). Necesita un nodo que ejecute sandboxes.

## Empezar

```bash
# 20 veces, 5 a la vez. NORIX_ITEM es el número de cada una
norix sandbox batch run --project ID_PROYECTO --name cuadrados --template python --count 20 \
  -- python3 -c 'import os; n = int(os.environ["NORIX_ITEM"]); print(n * n)'

# Una por cada línea de un archivo: la línea es la entrada estándar
norix sandbox batch run --project ID_PROYECTO --name evals --template mi-agente --lines casos.jsonl \
  --at-once 10 --timeout 300 --attempts 2 --artifact /root/informe -- python3 /root/evaluar.py
```

Muestra cada elemento cuando termina, y el código de salida es 1 si alguno fue mal. Puedes cerrar el terminal: el lote sigue. Con `--detach` solo escribe su id.

```bash
norix sandbox batch ls
norix sandbox batch results evals --state failed
norix sandbox batch artifacts evals 7 --file siete.tar.gz
norix sandbox batch cancel evals
norix sandbox batch rm evals
```

Para dar a cada elemento un nombre, una orden o variables propias, usa `--items` con un archivo JSON: `[{"name": "corto", "command": ["./test", "corto"], "env": {"SEED": "1"}, "input": "…"}]`.

Con los SDK, los resultados llegan según terminan:

```python
batch = client.batch(project, ["python3", "-c", "print(int(input()) ** 2)"],
                     [{"input": str(n)} for n in range(20)], sandbox={"template": "python"}, max_concurrency=10)
for run in batch.results():
    print(run.name, run.state, run.stdout)
```

## Qué tiene cada elemento

- Un sandbox nuevo, que termina con su orden. Sus opciones son las de `norix sandbox create`: la plantilla o la copia, el tamaño, `--allow`, `--secret`, `--credential`, `--model`, `--git`. No puede tener un volumen ni estar en una sesión: pon los datos en una [plantilla](./sandboxes.md#plantillas).
- `NORIX_ITEM`, su nombre o su número; `NORIX_ATTEMPT`; y `NORIX_BATCH_ID`.
- Su entrada, de hasta 256 KiB.

## Qué vuelve

| Estado | Qué significa |
|---|---|
| `waiting` | No empezó. El resumen dice por qué, si falta algo |
| `running` | Tiene su sandbox |
| `succeeded` | La orden terminó con 0 |
| `failed` | Terminó con otro número, o su sandbox no pudo arrancar: el mensaje lo dice |
| `timeout` | Tardó más que `--timeout`, 10 minutos si no lo dices. Los demás siguen |
| `cancelled` | Alguien canceló el lote |

- Los últimos 64 KiB de su salida y de sus errores, sin los valores de `--secret`. **Es una ayuda, no una garantía**: un programa puede escribir un secreto de otra forma.
- Con `--artifact`, los archivos y carpetas que digas, en un `.tar.gz` de hasta 100 MiB, también cuando la orden falla. Van al S3 de [Copias de seguridad](./ops.md#dónde-se-guardan), y sin uno el lote no empieza.
- Con `--attempts`, un elemento que falla o tarda demasiado empieza otra vez en un sandbox nuevo. Queda lo del último intento.
- Los resultados se guardan 30 días, y los 200 lotes más nuevos.

## Qué toma de tus servidores

- **Un lote deja libre un cuarto de la memoria y de los procesadores de cada nodo**, para tus apps y para los sandboxes que abren las personas. Si no hay sitio, los elementos esperan; eso no es un intento. Después de 7 días, fallan.
- Como mucho 50 a la vez en un lote, y 20 entre todos los lotes de la organización. `NORIX_SANDBOX_RUNS` en el panel cambia los 20. Con varios lotes, cada uno tiene su turno.
- La cuota del equipo cuenta como en cualquier sandbox, y las reglas de la organización también. Una regla que pide un sí para la orden para cada elemento hasta que [alguien contesta](./sandbox-approvals.md).
- Con un [modelo](./sandbox-models.md), todos los elementos gastan el mismo presupuesto. Cuando se acaba, reciben un `429`.
- Hasta 1000 elementos en un lote, y 8 MiB de entrada en total.

## Conviene saber

- Los sandboxes son de la persona que creó el lote. Si deja la organización o ya no puede usar sandboxes, lo que no empezó falla.
- **Un elemento puede ejecutarse dos veces** si el panel se para mientras corre, por ejemplo en una actualización: empieza otra vez en un sandbox nuevo. No cuentes con un número exacto de veces si cambia algo fuera.
- Solo los propietarios y administradores ven lo que escribieron los elementos.

En la API: `CreateSandboxBatch`, `GetSandboxBatch`, `ListSandboxRuns`, `CancelSandboxBatch` y `DeleteSandboxBatch`, y `GET /api/sandbox-runs/{id}/artifacts` ([referencia](../../reference/sandbox-api.md)).
