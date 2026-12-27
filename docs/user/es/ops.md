# Ops y copias

> Una copia contiene toda la base de datos del panel. Solo los roles **owner** y **admin** pueden crearla, descargarla o restaurarla; los miembros solo ven la lista.
>
> `GET /metrics` (formato Prometheus) necesita un [token de acceso personal](access.md): `Authorization: Bearer <token>`. Devuelve las métricas de la organización del token.

**Backups** (`/ops`) tiene las copias del panel: usuarios, proyectos, apps y sus ajustes. No tiene los datos de tus bases de datos ni de tus volúmenes.

- **Crear una copia** guarda un archivo en la carpeta de `NORIX_BACKUP_DIR`, en el servidor del panel. Si falla, la lista dice por qué.
- **Descargar** te da ese archivo. Guarda uno en otro sitio: si pierdes el servidor, pierdes las copias que están en él.
- **Restaurar** devuelve el panel a ese momento. Para confirmarlo escribes una palabra.

Las alertas están en **Observabilidad**.

## Costumbre recomendada

Haz una copia **antes** de actualizar ([guía](../../UPDATE_AND_UNINSTALL.es.md)). Después comprueba `/healthz` y que los nodos están conectados. Si Postgres va en Docker con otro nombre, usa `NORIX_PG_DOCKER`. Para restaurar usa `MIGRATION_DATABASE_URL`, porque hace falta permiso para `DROP SCHEMA`. También puedes usar `scripts/backup-postgres.sh` o `pg_dump` en el servidor.

## Los tres tipos de copia

| Qué | Dónde se hace | Qué guarda |
|---|---|---|
| El panel | **Backups** (`/ops`) | Usuarios, proyectos, configuración y secretos del panel. No los datos de tus apps |
| Una base de datos creada por Norix | La página de la base de datos ([Bases de datos](./databases.md#copias)) | Los datos de esa base de datos |
| Un volumen de una app | **Hacer copia** junto al volumen ([Volúmenes](./volumes.md)) | Los ficheros de ese volumen, en un `tar` en su servidor |

Una no sustituye a otra. Restaurar el panel no cambia tus bases de datos ni tus volúmenes, pero el panel olvida todo lo creado después de esa copia. Para recuperar los secretos necesitas además la misma `NORIX_BUILD_SECRETS_KEY`, que no está en la copia.

## Notificaciones de proyecto

Cada proyecto puede avisar de despliegues y nodos caídos a webhook, Slack, Discord o email. Configúralo en **Notificaciones**, en el menú.

| Tipo | Destino | Notas |
|---|---|---|
| `webhook` | URL HTTPS | Cuerpo JSON con los campos del evento |
| `slack` | Incoming webhook | Envía `{ "text": "…" }` |
| `discord` | Incoming webhook | Envía `{ "content": "…" }` |
| `email` | Dirección | Requiere `NORIX_SMTP_ADDR` y `NORIX_SMTP_FROM` en el panel |

Eventos: `deploy.succeeded`, `deploy.failed`, `node.down`, `backup.failed` (una [copia automática de una base de datos](./databases.md#copias-automáticas)). El panel escribe una fila de outbox en la misma transacción del tenant y un worker la entrega con reintentos (hasta 6). El destino se cifra; la API solo devuelve una pista del host (o el email), nunca la ruta secreta.

Las URLs de webhook pasan por la misma validación SSRF que los clones Git, y Norix comprueba otra vez la dirección al conectar. Destinos privados o loopback necesitan `NORIX_GIT_SSRF_ALLOWLIST`. `NORIX_ALERT_WEBHOOK_URL` sigue siendo el webhook global de ops; los canales de proyecto son la ruta por app.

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
