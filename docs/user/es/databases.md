# Bases de datos

**Databases** gestiona instancias de **bases de datos de app** (PostgreSQL, MySQL, MariaDB, Redis) que Norix ejecuta como contenedores en un worker.

## Crear

1. Abre **Bases de datos** → **Nueva base de datos**
2. Elige el proyecto, el entorno y el motor, y escribe un nombre. Las copias automáticas vienen activadas, cada día a las 3:00 (UTC): ahí mismo puedes cambiarlas
3. La página de la base de datos dice qué está haciendo Norix. Si falla, dice por qué
4. Cuando está en marcha, [conecta tu app](#conectar-una-app)

Las credenciales van cifradas en reposo (`NORIX_BUILD_SECRETS_KEY`). Los datos viven en un **volumen Docker con nombre** en el nodo asignado — no se replican entre nodos.

## Conectar una app

1. Abre la base de datos y pulsa **Conectar a una app** (owner o admin).
2. Elige la app. La variable es `DATABASE_URL`, o `REDIS_URL` para Redis: cámbiala si tu app usa otro nombre.
3. Pulsa **Conectar y desplegar**. Norix guarda la dirección con su contraseña en la app y la despliega.

Si la app está en otro nodo, Norix la despliega en el nodo de la base de datos. Una app con [volúmenes](./volumes.md) no puede moverse, y la página te lo dice antes.

Para usar la dirección en otro sitio, pulsa **Copiar la dirección**. Norix apunta en la auditoría quién lee la contraseña.

La app tiene que estar en el **mismo [entorno](./environments-variables.md#entornos)** y en el **mismo servidor** que la base de datos. Comparten una red privada, en la que la base de datos tiene un nombre fijo (`norix-mdb-…`). Las apps de otros entornos y proyectos están en otras redes y no llegan a ella.

- Una app que ya estaba en marcha antes de actualizar Norix entra en la red en su próximo despliegue.
- Si la app está en otro servidor, usa la dirección del servidor de la base de datos y su puerto, y define `NORIX_MANAGED_DB_BIND` (mira [Acceso por red](#acceso-por-red)).
- Para conectarte desde el propio servidor, usa `127.0.0.1` y el puerto que aparece en **Ajustes**.

## Acceso por red

Desde fuera de su entorno, una base de datos nueva solo acepta conexiones de la misma máquina (`127.0.0.1`), en el puerto que aparece en **Ajustes**. Docker publica los puertos saltándose `ufw`, así que una base de datos abierta sería accesible desde internet.

Para usar otra dirección, como la IP privada del nodo en tu red privada, define `NORIX_MANAGED_DB_BIND` en `agent.env` y reinicia el agent. Con `0.0.0.0` acepta conexiones de cualquier sitio. El ajuste se aplica a los contenedores creados después del cambio.

**Las bases de datos creadas antes de esta versión siguen escuchando en todas las interfaces**, porque cerrarlas exige un reinicio. El agent escribe un aviso en el log por cada una. Para cerrar una, quita su contenedor en el nodo: el agent lo vuelve a crear en unos segundos, con los mismos datos y puerto.

```bash
docker ps --filter label=norix.managed_database_id   # 0.0.0.0:… significa abierta
docker stop norix-mdb-<id> && docker rm norix-mdb-<id>   # nunca añadas -v
```

Si una app se conecta por la dirección del nodo, dejará de funcionar al cerrar la base de datos. Define antes `NORIX_MANAGED_DB_BIND`.

## Eliminar

Owner/admin (roles mutadores) pueden eliminarla en **Ajustes**, escribiendo su nombre para confirmar. Norix marca `deleting`, pide al agent `stop` (quitar) el contenedor y luego borra el registro de la API. Las copias y el volumen Docker con los datos se quedan en el servidor, y las copias en S3 también, hasta que los borres.

## Motores

| Motor | Imagen | Puerto |
|---|---|---|
| PostgreSQL | `postgres:16-alpine` | puerto host → 5432 |
| MySQL | `mysql:8.4` | → 3306 |
| MariaDB | `mariadb:11.8` | → 3306 |
| Redis | `redis:7-alpine` | → 6379 |

**¿MySQL o MariaDB?** Usa la que pida tu app. Si acepta las dos, MariaDB necesita menos memoria: 92 MiB con una base de datos vacía, y MySQL 425 MiB (medido el 2026-12-31, con 4 núcleos). No son el mismo programa, y la copia de una no vale para la otra. La dirección de las dos empieza por `mysql://`, que es lo que leen casi todas las librerías.

Norix no crea bases de datos MongoDB. Puedes ejecutar una como app o en un [stack de Compose](./compose-stacks.md).

## Copias

Abre la base de datos → **Copias** → **Hacer una copia ahora**. La página muestra cuándo termina, cuánto ocupa o por qué ha fallado.

- El agent hace la copia en el servidor de la base de datos, con la herramienta de cada motor (`pg_dump`, `mysqldump`, `mariadb-dump`, `redis-cli --rdb`).
- El fichero cuenta como copia solo después de comprobarlo. PostgreSQL lo lee entero, Redis comprueba su suma de control y en MySQL y MariaDB Norix busca la línea que `mysqldump` escribe al final.
- Los ficheros están en `db-backups/`, dentro del directorio de trabajo del agent (`NORIX_AGENT_WORKDIR`), y solo puede leerlos el usuario del agent. **Un fichero en el mismo servidor no te protege si pierdes el servidor**, así que [guárdalas también fuera](./ops.md#dónde-se-guardan).

### Copias automáticas

El panel da a cada base de datos nueva una copia al día, si no eliges otro horario. Pulsa **Cambiar el horario** para copiarla cada hora, día o semana. Las horas son UTC, y el formulario muestra también tu hora local. Con la API (`SetManagedDatabaseBackups`) puedes usar cualquier horario de cinco campos, como en `crontab`.

- Norix guarda las últimas copias automáticas: 7, si no lo cambias (de 1 a 100). Borra las más antiguas después de la próxima copia buena, en el servidor y en S3.
- Una copia que falla nunca borra una buena.
- Si el panel estaba apagado a esa hora, hace una copia cuando vuelve. Si hay otra copia o una restauración en marcha, espera.
- Cuando falla una copia automática, la página dice por qué y Norix envía el aviso `backup.failed` ([avisos](./ops.md)). Los canales que ya tenías para fallos también lo reciben.
- Sin horario no se borra nada.

### Borrar una copia

Las copias que haces a mano se quedan hasta que pulses **Borrar**. El fichero se borra del servidor y de S3. Si el servidor no está conectado, se borra cuando vuelva.

Los servidores necesitan la misma versión del agent que el panel. Un agent anterior hace las copias, pero no borra los ficheros antiguos.

### Copia en S3

Elige el sitio en **Backups** → **Dónde se guardan** ([cómo](./ops.md#dónde-se-guardan)). Es un solo sitio para todas las copias. El agent nunca recibe las claves: recibe una URL que vale para un solo fichero.

También puedes definirlo con estas variables del servidor del panel. El sitio que eliges en el panel manda sobre ellas.

| Variable | Valor |
|---|---|
| `NORIX_BACKUP_S3_BUCKET` | Nombre del bucket |
| `NORIX_BACKUP_S3_ACCESS_KEY_ID`, `NORIX_BACKUP_S3_SECRET_ACCESS_KEY` | Claves que pueden leer, escribir y borrar en él (`s3:GetObject`, `s3:PutObject`, `s3:DeleteObject`) |
| `NORIX_BACKUP_S3_REGION` | `us-east-1` si está vacía |
| `NORIX_BACKUP_S3_ENDPOINT` | Para otros servicios compatibles con S3. Los servidores tienen que llegar a él |

Cada fichero es una sola subida, y S3 acepta así hasta 5 GB.

## Restaurar

Pulsa **Restaurar** junto a una copia. Lo guardado después de esa copia se pierde: haz antes otra si lo necesitas.

| Motor | Durante la restauración | Si falla |
|---|---|---|
| PostgreSQL | La base de datos sigue en marcha | No cambia nada: es una sola transacción |
| MySQL, MariaDB | Sigue en marcha, y las apps pueden verla a medio restaurar | Norix recupera una copia que hace antes de empezar |
| Redis | Se para unos segundos | Norix recupera los datos anteriores |

En PostgreSQL, MySQL y MariaDB, las tablas creadas después de la copia se quedan. Si alguna depende de una tabla de la copia, PostgreSQL rechaza la restauración y dice cuál.

### Copias hechas antes de la 1.0.0-rc.1

Norix no las ofrece. Podían ser ficheros vacíos que parecían buenas copias ([#511](https://github.com/D2LE2/norix/issues/511)). Siguen en `NORIX_BACKUP_DIR`, en el servidor del panel. **Haz una copia nueva después de actualizar.**

## Ops

1. Los datos son locales al nodo.
2. El Postgres del panel (instalación) es distinto de estas DBs de app.
3. Lista y detalle usan los mismos estados (`provisioning` / `ready` / `failed` / `deleting`).
