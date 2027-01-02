# Bases de datos

**Databases** gestiona instancias de **bases de datos de app** (PostgreSQL, MySQL, MariaDB, Redis) que Norix ejecuta como contenedores en un worker. La CI hace el ciclo completo con los cuatro motores en amd64 y en arm64.

## Crear

1. Abre **Bases de datos** → **Nueva base de datos**
2. Elige el proyecto, el entorno y el motor, y escribe un nombre. Las copias automáticas vienen activadas, cada día a las 3:00 (UTC): ahí mismo puedes cambiarlas. En **Más opciones**, la memoria como máximo: 512 MB
3. La página de la base de datos dice qué está haciendo Norix. Si falla, dice por qué
4. Cuando está en marcha, [conecta tu app](#conectar-una-app)

Las credenciales van cifradas en reposo (`NORIX_BUILD_SECRETS_KEY`). Los datos viven en un **volumen Docker con nombre** en el nodo asignado. Una base de datos PostgreSQL puede tener además [una réplica viva en otro servidor](#una-réplica-viva-en-otro-servidor).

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

## Lo que gasta

Su resumen enseña el procesador y la memoria de la última hora, [como el de una app](projects-workloads.md#lo-que-gasta).

### Su memoria

Una nueva del panel puede usar 512 MB como máximo, y así no deja sin memoria a tus apps. Una de antes, o creada con la API, la CLI, Terraform o un servicio preparado, no tiene límite hasta que lo pones: su resumen lo dice, con **Poner un límite**.

- Cámbialo en **Ajustes**, o con `norix databases memory shop 1024`. Con `none` lo quitas. **La base de datos no se para.** Su réplica tiene el mismo límite
- Norix no acepta un límite que deje libre menos de una décima parte, porque la base de datos se reiniciaría
- Al 90 % del límite, su resumen dice que le queda poca memoria. Si llega al límite, se reinicia
- Redis usa el 80 % para tus datos. Si se llena, rechaza datos nuevos y nunca borra los que tiene
- El límite es memoria reservada: cuenta cuando Norix elige un servidor para una app, y en la cuota del equipo
- El agente del servidor tiene que ser 1.0.0 o posterior. Si es anterior, el panel lo dice y la base de datos sigue sin límite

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
- Una copia tiene los datos de la base de datos, y no los usuarios que tú o una app creéis en PostgreSQL, MySQL o MariaDB. En el mismo servidor siguen ahí después de restaurar. En uno nuevo, créalos otra vez, o usa el usuario que da Norix.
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

## Una réplica viva en otro servidor

Una base de datos PostgreSQL puede tener una **réplica**: una segunda copia en otro servidor que recibe cada cambio al momento. Si pierdes el servidor de la principal, la réplica ocupa su lugar, y pierdes segundos en vez de volver a la última copia de seguridad.

**No sustituye a las copias de seguridad.** Si alguien borra una tabla por error, la réplica también la borra.

Necesitas dos servidores en la [red privada](./network.md#red-privada-wireguard-48).

1. Abre la base de datos, entra en **Réplica** y pulsa **Añadir una réplica** (owner o admin).
2. Elige el nodo. Norix propone el que tiene más disco libre.
3. Espera a que diga **Al día**. La página siempre dice hasta qué momento lo tiene todo la réplica.

Con la CLI:

```bash
norix databases replica add shop               # o --node NOMBRE para elegir el servidor
norix databases show shop                      # cuánto le falta a la réplica
```

La base de datos principal no se para ni se reinicia. La primera copia puede tardar si hay muchos datos.

### Pasar la réplica a principal

Pulsa **Pasar a principal**. Antes de cambiar nada, Norix dice qué apps van con la base de datos y cuáles no pueden. Si el nodo de la principal no responde, un aviso rojo lo dice en la página de la base de datos, con el mismo botón. Con la CLI:

```bash
norix databases replica promote shop           # dice qué pasaría
norix databases replica promote shop --yes
```

- **Los dos servidores funcionan** (por ejemplo, quieres vaciar uno): la base de datos se para unos segundos, la réplica recibe los últimos datos y ocupa su lugar. **No se pierde nada.** Si a la réplica le falta algo, la principal arranca otra vez y Norix dice por qué.
- **El servidor de la principal no responde**: Norix dice hasta qué momento lo tiene todo la réplica. Lo que se escribió después se puede perder. En el panel hay que confirmarlo y escribir el nombre de la base de datos; en la CLI, añade `--primary-is-lost`. Hazlo solo si ese servidor está apagado o lo has perdido. Si solo está sin red, sus apps todavía pueden escribir allí, y esos datos no llegan a la nueva.

La dirección de la base de datos no cambia. En menos de un minuto, Norix despliega en el servidor nuevo las apps que tienen esa dirección en sus variables. Las apps con volúmenes y las de Compose no se pueden mover solas: la página de la base de datos y `norix databases show` dicen cuáles son.

### Cuando vuelve el servidor antiguo

Norix para su base de datos antigua, que no vuelve a aceptar datos. Los que tenía siguen en el volumen que dice la página de la base de datos, en **La principal de antes**, por si necesitas algo de los últimos segundos. Para volver a tener una réplica, pulsa allí **Añadir una réplica**: puede estar en ese mismo servidor. Cuando no necesites los datos antiguos, borra allí el volumen con `docker volume rm NOMBRE`.

Si eliminas ese servidor de Norix antes de que vuelva, Norix ya no puede decirle nada: apágalo del todo.

### Después de restaurar el panel

Si [restauras el panel](./ops.md#restaurar) desde una copia hecha **antes** de cambiar de principal, esa copia dice que la antigua sigue siendo la principal. Los servidores recuerdan el último cambio y no vuelven atrás: dejan la base de datos como está, y su página lo dice.

1. Mira qué servidor tiene los datos buenos: `docker ps --filter label=norix.managed_database_id` dice dónde está en marcha.
2. Haz una copia con `pg_dump`.
3. En el servidor que el panel muestra para la base de datos, borra `database-orders.json` en la carpeta de trabajo del agente y reinicia el agente. La base de datos arranca allí con sus datos antiguos.
4. Restaura en ella tu copia, y para el contenedor del otro servidor.

### Qué conviene saber

- Si la réplica se para, la principal le guarda hasta **2 GB** de cambios. Después la réplica no puede seguir: quítala y añádela otra vez.
- Cuando una réplica lleva 5 minutos sin datos nuevos, Norix envía el aviso `replica.late` ([avisos](./ops.md#avisos)).
- Mientras tiene réplica, Docker no arranca solo la principal al reiniciar el servidor: lo hace el agente, cuando llega al panel. Así una principal antigua nunca vuelve sola.
- La copia va siempre cifrada, con un usuario que solo puede copiar, y el puerto solo existe en la red privada. Si el servidor de la principal tiene un cortafuegos, deja entrar esa red: `ufw allow in on wg-norix`.
- Las copias de seguridad que solo están en el servidor antiguo se quedan allí. [Guárdalas también fuera](./ops.md#dónde-se-guardan).
- Para eliminar la base de datos, quita antes su réplica, en **Réplica** o con `norix databases replica rm shop --yes`. También sirve para dejar un cambio a medias; la principal arranca otra vez cuando el servidor de la réplica confirma que se paró. Si ese servidor está perdido, elimínalo en **Nodos**.
- Actualiza antes los agentes de los dos servidores.

## Ops

1. Los datos son locales al nodo, salvo que la base de datos tenga una [réplica](#una-réplica-viva-en-otro-servidor).
2. El Postgres del panel (instalación) es distinto de estas DBs de app.
3. Lista y detalle usan los mismos estados (`provisioning` / `ready` / `failed` / `deleting`).
