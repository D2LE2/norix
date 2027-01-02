# Ops y copias

> Una copia contiene toda la base de datos del panel. Solo los roles **owner** y **admin** pueden crearla, descargarla o restaurarla; los miembros solo ven la lista.
>
> `GET /metrics` (formato Prometheus) necesita un [token de acceso personal](access.md): `Authorization: Bearer <token>`. Devuelve las métricas de la organización del token. Los objetivos y las alertas para tu Prometheus están en [Objetivos de servicio](../../runbooks/SLO.es.md).

**Backups** (`/ops`) tiene las copias del panel: usuarios, proyectos, apps y sus ajustes. No tiene los datos de tus bases de datos ni de tus volúmenes.

- **Crear una copia** guarda un archivo en la carpeta de `NORIX_BACKUP_DIR`, en el servidor del panel. Si falla, la lista dice por qué.
- **Descargar** te da ese archivo. Guarda uno en otro sitio: si pierdes el servidor, pierdes las copias que están en él. Para sacar una cada día, y para ponerla en un servidor nuevo: [Se ha perdido el servidor del panel](../../runbooks/DISASTER_RECOVERY.es.md).
- **Restaurar** devuelve el panel a ese momento. Para confirmarlo escribes una palabra.

## Dónde se guardan

Hasta que elijas un sitio fuera, cada copia está en el mismo servidor que sus datos. En **Backups** → **Dónde se guardan**, elige **Guardarlas también fuera**. Basta con un sitio para el panel, las bases de datos y los volúmenes.

1. En tu servicio (Cloudflare R2, Amazon S3, Backblaze B2 u otro compatible con S3) crea un bucket que **no sea público**, y una clave que pueda leer, escribir y borrar archivos solo en él.
2. Escribe el bucket, la dirección, el identificador de la clave y la clave secreta. La dirección no lleva el nombre del bucket:

| Servicio | Dirección |
|---|---|
| Cloudflare R2 | `https://<id de la cuenta>.r2.cloudflarestorage.com` |
| Amazon S3 | `https://s3.<región>.amazonaws.com` |
| Backblaze B2 | `https://s3.<región>.backblazeb2.com` |
| Otro | La que te muestre. El panel y los nodos tienen que llegar a ella |

3. **Comprobar y guardar** escribe, lee y borra un archivo pequeño. Si algo va mal, la página dice qué y no cambia nada.

- La clave secreta se guarda cifrada con `NORIX_BUILD_SECRETS_KEY`, y nadie puede volver a leerla en el panel ni en la API. Los nodos nunca la reciben.
- Solo el owner y los admin pueden cambiarlo. Los demás ven qué sitio es.
- Las copias que ya tienes se quedan donde están, también si cambias de sitio después. Norix conserva la clave del sitio anterior para restaurarlas y borrarlas.
- **Comprobar** lo prueba otra vez. Un panel configurado con [`NORIX_BACKUP_S3_…`](./databases.md#copia-en-s3) sigue funcionando, y la página lo dice.
- Con la API: `GET` y `PUT /api/ops/destination`, y `POST /api/ops/destination/check`.

Una copia del panel también se queda en su servidor. Si no puede salir fuera, la copia sigue siendo buena y la lista dice por qué solo está ahí. En el bucket está en `norix/managed/panel/`. Antes de restaurar, Norix comprueba que el archivo es el que guardó. En un servidor nuevo no tiene con qué compararlo, así que usa solo un archivo del que te fíes: una copia del panel puede ejecutar órdenes en el servidor que la restaura.

Lo que ha fallado está en **Métricas**.

## Costumbre recomendada

Haz una copia **antes** de actualizar ([guía](../../UPDATE_AND_UNINSTALL.es.md)). Después comprueba `/healthz` y que los nodos están conectados. Si Postgres va en Docker con otro nombre, usa `NORIX_PG_DOCKER`. Para restaurar usa `MIGRATION_DATABASE_URL`, porque hace falta permiso para `DROP SCHEMA`. También puedes usar `scripts/backup-postgres.sh` o `pg_dump` en el servidor.

## Los tres tipos de copia

| Qué | Dónde se hace | Qué guarda |
|---|---|---|
| El panel | **Backups** (`/ops`) | Usuarios, proyectos, configuración y secretos del panel. No los datos de tus apps |
| Una base de datos creada por Norix | La página de la base de datos ([Bases de datos](./databases.md#copias)) | Los datos de esa base de datos |
| Un volumen de una app | **Copias** en el menú de la app ([Volúmenes](./volumes.md#copias)) | Los archivos de ese volumen |

Una no sustituye a otra. Restaurar el panel no cambia tus bases de datos ni tus volúmenes, pero el panel olvida todo lo creado después de esa copia. Para recuperar los secretos necesitas además la misma `NORIX_BUILD_SECRETS_KEY`, que no está en la copia.

## Avisos

**Avisos**, en el menú, dice dónde escribe Norix cuando algo falla. **Añadir un destino** pregunta dónde, el enlace o la dirección, y cuándo. Envía un mensaje de prueba al momento, y **Probar** envía otro cuando quieras.

Un destino avisa de **todos los proyectos**, también de los que crees después, o de uno solo. Si un mensaje no llega, la lista dice por qué.

| Tipo | Qué pide | Cómo conseguirlo |
|---|---|---|
| `slack` | Enlace de un webhook | En Slack: Apps, Incoming Webhooks, Añadir a Slack |
| `discord` | Enlace de un webhook | Ajustes del canal, Integraciones, Webhooks |
| `telegram` | Clave de un bot, y el chat | Escribe `/newbot` a @BotFather. Mete el bot en el chat, y usa el `@nombre` del canal o el número del chat |
| `email` | Dirección | El panel necesita un servidor de correo: mira abajo |
| `webhook` | Dirección HTTPS | Otro programa: recibe un JSON con los datos del suceso |

El correo necesita un servidor. Añade estas variables a los ajustes del panel (`/etc/norix/control-plane.env`, o `/data/norix/source/.env` con Docker) y arráncalo otra vez:

```bash
NORIX_SMTP_ADDR=smtp.example.com:587
NORIX_SMTP_FROM=norix@example.com
NORIX_SMTP_USER=norix@example.com   # si el servidor lo pide
NORIX_SMTP_PASSWORD=...
```

Sucesos: `export.late` (los [logs](./log-drains.md) o la [auditoría](./audit-export.md) llevan 15 minutos sin llegar fuera), `replica.late` (la [réplica de una base de datos](./databases.md#una-réplica-viva-en-otro-servidor) lleva 5 minutos sin datos nuevos), `deploy.failed`, `node.down`, `node.disk_low` ([el disco de un nodo](#el-disco-de-cada-nodo)), `backup.failed` (una [copia automática de una base de datos](./databases.md#copias-automáticas)), `job.failed` (una [tarea programada](./cron-jobs.md)), `wake.failed` (una [app que duerme sin visitas](./idle-apps.md#si-no-despierta) no ha despertado), `sandbox.waits` (un sandbox [espera a una persona](./sandbox-approvals.md)), `sandbox.changed` (un sandbox [cambió de estado](./sandboxes.md#mientras-pasa); puede haber muchos, así que nadie los recibe sin elegirlos) y `deploy.succeeded`. El panel guarda el mensaje en la misma transacción que el suceso, y lo intenta hasta 6 veces, esperando cada vez más. Los enlaces y las claves se guardan cifrados; la API solo devuelve el servidor, la dirección o el chat.

Con la API: `ProjectService.UpsertNotificationChannel` sin `project_id` es para todos los proyectos, el destino de Telegram es `<clave> <chat>`, y `TestNotificationChannel` envía una prueba.

Los enlaces pasan los mismos controles que las direcciones de Git, y Norix comprueba la dirección otra vez al conectar. Una dirección privada necesita `NORIX_GIT_SSRF_ALLOWLIST`. La variable `NORIX_ALERT_WEBHOOK_URL` sigue existiendo para las alertas de todo el panel.

## El disco de cada nodo

Cada despliegue deja una imagen en su nodo. Cada nodo con Docker dice cuánto espacio queda donde Docker guarda sus datos, y puede borrar las imágenes que nadie necesita (#732). Actualiza los agents: uno más antiguo no hace ninguna de las dos cosas, y nunca da un aviso falso.

**El aviso.** Con menos del 15 % libre, Norix manda `node.disk_low` a las [notificaciones](#avisos). Con menos del 5 % manda uno urgente. Cada uno llega una vez, y solo se repite si antes el disco tuvo 5 puntos más que el límite.

**En el panel.** Inicio dice lo primero qué nodo tiene poco espacio. La página del nodo enseña qué llena su disco y enciende o apaga la limpieza automática, y **Liberar espacio** enseña la lista exacta antes de borrar nada.

**La limpieza** la empiezas tú. Norix no borra nada por su cuenta hasta que la enciendas en ese nodo.

**Lo que se borra:** las imágenes que Norix construyó o descargó y que no usa ninguna app, versión guardada, tarea programada, construcción sin terminar ni contenedor, en marcha o parado. Y la parte más antigua de la caché de construcción, cuando pasa de 10 GB. Esa caché es del Docker del nodo, así que también tiene lo que construyas a mano allí; Norix solo la limita en un nodo donde construye.

**Lo que se queda, siempre:**

- Los volúmenes.
- Las imágenes que Norix no construyó ni descargó, y las que el agent descargó antes de esta versión.
- Las [versiones a las que puedes volver](./releases-rollback.md), porque una imagen construida por Norix puede estar solo en ese nodo.
- Lo que se usó en la última hora, y todo mientras el nodo no tenga conexión con el panel.
- Las imágenes de las apps con Compose, y todo en los nodos con nerdctl.

```bash
norix nodes clean <nodo> --dry-run        # solo la lista
norix nodes clean <nodo> --yes            # borra exactamente esa lista
norix nodes clean <nodo> --automatic on   # desde ahora, por su cuenta; off la apaga
```

La automática se hace una vez al día, y hasta una vez por hora mientras el disco esté casi lleno.

El tamaño de la lista es lo máximo que puede liberar, porque las imágenes comparten partes. La API tiene también `frees_bytes`, lo que solo tiene esa imagen: borrarla libera al menos eso.

**Qué llena el disco.** El agent lo mide al arrancar, cada seis horas y después de cada limpieza: los volúmenes de las apps y bases de datos, las imágenes que se quedan y lo que liberaría una limpieza. Es aproximado, y las imágenes de las apps con Compose cuentan como el resto del servidor.

| Variable del panel | Por defecto | Qué hace |
|---|---|---|
| `NORIX_BUILD_CACHE_MB` | `10240` | Límite de la caché de construcción. `0`: sin límite |
| `NORIX_DISK_LOW_PERCENT` | `15` | Espacio libre para el aviso, y para limpiar antes del día siguiente |
| `NORIX_DISK_CRITICAL_PERCENT` | `5` | Espacio libre para el aviso urgente |

Con la API: `AgentService.CleanNodeImages` con `list_only`, después `GetNodeImageCleanup` hasta que esté `done`, y `CleanNodeImages` con el `list_id` de esa lista, que vale una hora. `SetNodeImageCleanup` enciende la automática. `ListNodeImageCleanups` tiene las últimas, también las automáticas. Los nodos de `ListNodes` y `GET /api/metrics` tienen el total, el espacio libre y el aviso; `ListNodes` tiene además `disk_use`, lo que llena el disco. Una limpieza que empezó una persona está en `GET /api/tasks` hasta que termina.

## Retención de logs

El líder del panel poda `workload_logs`, `build_logs` y `log_segments` cada ~20 s, por edad, por número de líneas y por bytes. La ficha de la app muestra esos defaults encima de los paneles de logs. Un despliegue de imagen solo tiene logs de runtime; los de build aparecen tras un build desde git. Reinicia el proceso después de cambiar las variables.

| Variable | Default | Significado |
|---|---|---|
| `NORIX_LOG_RETENTION_DAYS` | `14` | Borra filas más viejas. `0` desactiva la poda por edad. |
| `NORIX_WORKLOAD_LOG_MAX_LINES` | `500` | Líneas más nuevas que se conservan por app. |
| `NORIX_BUILD_LOG_MAX_LINES` | `800` | Líneas más nuevas por build. |
| `NORIX_LOG_SEGMENT_MAX_LINES` | `5000` | Segmentos más nuevos por organización. |
| `NORIX_LOG_RETENTION_BYTES` | `33554432` (32 MiB) | Bytes más nuevos por app. `0` desactiva el tope de bytes. |
| `NORIX_BUILD_LOG_RETENTION_BYTES` | `33554432` | Bytes más nuevos por build. |
| `NORIX_LOG_SEGMENT_RETENTION_BYTES` | `67108864` (64 MiB) | Bytes más nuevos por organización. |

Un valor no numérico vuelve al default. El tope de líneas se recorta a su rango. Un tope de bytes fuera de 0–10 GiB vuelve al default. El tope de líneas también se aplica cuando el agent envía logs, así que un pico no espera a la siguiente limpieza. Reinicia el panel después de cambiar estas variables.

## Restaurar

La lista de copias no vuelve atrás: las más nuevas se quedan, y puedes volver a ellas. Si una restauración falla, el panel no cambia y puedes probar otra vez con la misma copia.

Restaurar sustituye el esquema `public` de la base del panel. Un `pg_dump` plano solo trae `CREATE`, así que cargarlo encima de una base que ya tiene `alert_events` falla con `relation already exists` (psql exit 3).

El panel vuelca con `--clean --if-exists` y, antes de `psql -f`, corta las otras sesiones y hace `DROP SCHEMA public CASCADE`. Todo va en una sola transacción: si la restauración falla, la base queda como estaba. No hace falta reiniciar el panel. Los dumps viejos, sin `DROP`, se restauran igual. También los de `pg_dump` 17 y posteriores, aunque el servidor sea PostgreSQL 16.
