# Tareas programadas

Una tarea programada ejecuta una orden a una hora, y termina: un informe cada noche, una limpieza cada hora. Norix guarda cómo acabó cada ejecución y lo que escribió. English: [../cron-jobs.md](../cron-jobs.md).

## Crear una

**Nuevo recurso → Tarea programada**. Elige qué usa, escribe la orden y elige cada cuánto. Debajo ves las tres próximas veces, en la zona horaria de tu navegador. En **Más opciones** está qué hacer si la anterior no ha acabado, si falla, y su tiempo máximo.

Su página tiene un resumen con la próxima vez y las cinco últimas ejecuciones, todas las **Ejecuciones** con lo que escribió cada una, sus **Variables** y sus **Ajustes**. Arriba, **Pausar** y **Ejecutar ahora**. Si la última ejecución falló, lo dicen la página e **Inicio**. Solo owner y admin pueden cambiar una tarea; toda la organización puede verla.

## Con la API

```bash
curl -sS "$NORIX/api/v1.JobService/CreateJob" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{
  "job": {
    "projectId": "…", "name": "informe nocturno",
    "workloadId": "…", "command": "bin/report --send",
    "schedule": "0 3 * * *", "timeZone": "Europe/Madrid"
  },
  "variables": {"MODE": "night"}
}'
```

| Campo | Qué hace |
|---|---|
| `workloadId` | Una app del mismo entorno. La tarea usa su imagen, recibe sus variables y está en su red privada. No tiene sus volúmenes |
| `image` | Otra imagen de Docker, en vez de una app. Tiene 512 MB de memoria |
| `command` | Lo mismo que escribirías en una terminal. Se ejecuta con `/bin/sh`, así que la imagen lo necesita. Solo puede quedar vacía con `image`: entonces la imagen ejecuta lo que trae |
| `schedule` | Cinco campos, como en `crontab`: minuto, hora, día del mes, mes y día de la semana |
| `timeZone` | Un nombre como `America/New_York`. Sin él, UTC |
| `concurrencyPolicy` | Si la anterior no ha acabado: `forbid` espera a la siguiente hora (lo normal), `allow` ejecuta las dos, hasta 10, y `replace` para la anterior |
| `maxRetries` | Cuántas veces lo intenta otra vez si falla, de 0 a 3. Espera 10 segundos, luego 20 y luego 30 |
| `timeoutSeconds` | Tiempo máximo de cada intento, hasta 24 horas. Sin él, una hora |
| `variables` | Las de la tarea, por encima de las de la app. Están cifradas, y la API solo devuelve sus nombres |

`GetJobTimes` da las tres próximas veces de un horario, o ninguna si no se ejecutaría nunca. `UpdateJob` con `"paused": true` para el horario; todavía puedes ejecutar la tarea a mano.

## Ver qué pasó

```bash
norix cron ls                # cuándo se ejecuta cada tarea, y cómo acabó la última vez
norix cron run JOB_ID        # ejecutarla ahora
norix cron history JOB_ID    # las últimas 100 ejecuciones
norix cron logs RUN_ID       # lo que escribió una ejecución
```

Una ejecución acaba bien cuando su orden termina con el código 0. Si no, dice por qué:

| `reason` | Qué significa |
|---|---|
| `exit` | Terminó con otro código, o necesitó más memoria de la que tiene |
| `timeout` | Tardó demasiado, y Norix la paró |
| `start` | No pudo empezar: no hay un nodo libre, o no se encontró la imagen |
| `lost` | Su nodo se fue a la mitad. **No se repite**, porque puede que haya hecho su trabajo |
| `replaced` | La siguiente la paró |

Una ejecución programada que falla llega a tus [avisos](./ops.md). Una que lanzaste a mano, no.

## Qué conviene saber

- **Cada hora se ejecuta una vez**, también con varias copias del panel y cuando la que manda muere en ese momento. Si el panel estaba apagado, se ejecuta una vez cuando vuelve, y no una por cada hora que pasó.
- **Cuando cambia la hora**, una hora fija se sigue ejecutando una vez. Si las 2:30 no existen esa noche, se ejecuta a las 3:30. Si llegan dos veces, la primera. «Cada hora» sigue el tiempo real.
- Empieza unos segundos después de su hora.
- Una tarea de una app que se construye desde Git se ejecuta en un nodo que tiene la app, porque la imagen está ahí. Despliega antes la app una vez.
- Una app con el acceso a internet limitado da el mismo límite a sus tareas, que empiezan un segundo después.
- Norix guarda los últimos 64 KiB que escribe cada intento, y las últimas 100 ejecuciones. El contenedor se borra al terminar.
- Una tarea cuenta como una app en los límites del equipo.
- Actualiza también los agentes. Con uno anterior, la ejecución falla y lo dice.
