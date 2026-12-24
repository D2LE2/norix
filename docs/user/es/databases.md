# Bases de datos

**Databases** gestiona instancias de **bases de datos de aplicación** (Postgres, MySQL, Redis) que Norix ejecuta como contenedores en un worker.

## Crear

1. Abre **Databases** → **New database**
2. Elige proyecto + motor + nombre
3. El estado empieza en `provisioning` hasta que el agent crea el contenedor
4. La página de detalle muestra el **progreso de aprovisionamiento** (cola → asignación → arranque) y hace poll hasta `ready` o `failed`
5. Cuando está `ready`, copia el **connection URI** (la contraseña aparece como `******` en la UI)
6. Si falla, el detalle muestra el **último error** del agent

Las credenciales van cifradas en reposo (`NORIX_BUILD_SECRETS_KEY`). Los datos viven en un **volumen Docker con nombre** en el nodo asignado — no se replican entre nodos.

## Acceso por red

Una base de datos nueva solo acepta conexiones de la misma máquina (`127.0.0.1`). Docker publica los puertos saltándose `ufw`, así que una base de datos abierta sería accesible desde internet.

Para usar otra dirección, como la IP privada del nodo en tu mesh, define `NORIX_MANAGED_DB_BIND` en `agent.env` y reinicia el agent. Con `0.0.0.0` acepta conexiones de cualquier sitio. El ajuste se aplica a los contenedores creados después del cambio.

**Las bases de datos creadas antes de esta versión siguen escuchando en todas las interfaces**, porque cerrarlas exige un reinicio. El agent escribe un aviso en el log por cada una. Para cerrar una, quita su contenedor en el nodo: el agent lo vuelve a crear en unos segundos, con los mismos datos y puerto.

```bash
docker ps --filter label=norix.managed_database_id   # 0.0.0.0:… significa abierta
docker stop norix-mdb-<id> && docker rm norix-mdb-<id>   # nunca añadas -v
```

Si una app se conecta por la dirección del nodo, dejará de funcionar al cerrar la base de datos. Define antes `NORIX_MANAGED_DB_BIND`.

## Eliminar

Owner/admin (roles mutadores) pueden **Eliminar** desde el detalle (confirmación AlertDialog). Norix marca `deleting`, pide al agent `stop` (quitar) el contenedor y luego borra el registro de la API. El volumen Docker con nombre puede quedar en el nodo hasta limpiarlo a mano.

## Motores

| Motor | Imagen | Puerto |
|---|---|---|
| PostgreSQL | `postgres:16-alpine` | puerto host → 5432 |
| MySQL | `mysql:8.4` | → 3306 |
| Redis | `redis:7-alpine` | → 6379 |

MongoDB está en el catálogo pero **aún no** se provisiona.

## Backups

> **No dependas todavía de estos backups.** Si el volcado falla, Norix puede guardar un fichero vacío y decir que ha ido bien, y restaurar puede no hacer nada ([#511](https://github.com/D2LE2/norix/issues/511)). Hasta que se corrija, haz tu propio volcado en el nodo y compruébalo.

Usa **Backup** sobre una instancia `ready`. El control plane hace dump con `docker exec` (`pg_dump` / `mysqldump` / Redis SAVE).

## Ops

1. Los datos son locales al nodo.
2. Problema conocido: el URI que se muestra lleva la contraseña oculta y apunta a `127.0.0.1`, así que una app no puede conectarse con él ([#512](https://github.com/D2LE2/norix/issues/512)).
3. El Postgres del control plane (instalación) es distinto de estas DBs de app.
4. Lista y detalle usan los mismos estados (`provisioning` / `ready` / `failed` / `deleting`).
