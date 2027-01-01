# Postgres en alta disponibilidad (Patroni): runbook y RPO (#52)

English: [POSTGRES_HA_FAILOVER.md](./POSTGRES_HA_FAILOVER.md)

Alta disponibilidad de laboratorio para la base de datos del control plane: **etcd + 2 nodos Patroni/Postgres + HAProxy**.

> No es un servicio gestionado. Úsalo para probar el cambio de servidor antes de producción, o elige un Postgres gestionado con garantía de disponibilidad.

## Componentes

| Componente | Función |
|---|---|
| etcd | Donde Patroni decide quién manda |
| `norix-patroni-1` / `-2` | Postgres 16 + Patroni |
| HAProxy `:5435` | Dirección única → solo al **primario** actual (comprueba `/primary` en `:8008`) |

Compose: `deploy/norix/docker-compose.patroni.yml`
Detalles y puertos: [`deploy/postgresql/patroni/README.md`](../../deploy/postgresql/patroni/README.md)

## Arrancar

```bash
cd deploy/norix
docker compose -f docker-compose.patroni.yml up -d
# Espera a que HAProxy acepte SQL:
PGPASSWORD=norix-patroni psql -h 127.0.0.1 -p 5435 -U postgres -c 'SELECT 1'
```

Crea una vez la base de datos y el rol de la aplicación. No uses `postgres` en las dos URL: un superusuario ignora la separación entre organizaciones (consulta [permisos de las migraciones](./MIGRATION_PERMISSIONS.es.md)).

```bash
export PGPASSWORD=norix-patroni
psql -h 127.0.0.1 -p 5435 -U postgres -c 'CREATE DATABASE norix'
psql -h 127.0.0.1 -p 5435 -U postgres -c "CREATE ROLE norix_app LOGIN PASSWORD 'CHANGE_APP'"
```

Apunta el control plane a la dirección única y arráncalo como siempre. Él crea las tablas y los permisos:

```bash
export DATABASE_URL='postgres://norix_app:CHANGE_APP@127.0.0.1:5435/norix?sslmode=disable'
export MIGRATION_DATABASE_URL='postgres://postgres:norix-patroni@127.0.0.1:5435/norix?sslmode=disable'
```

## RPO y RTO

| Medida | En el laboratorio | Notas |
|---|---|---|
| **RPO** (datos que se pueden perder) | ≤ ~1 MiB de WAL | `maximum_lag_on_failover: 1048576`. La réplica es **asíncrona** por defecto: una caída puede perder las últimas transacciones |
| **RTO** (tiempo sin servicio) | normalmente menos de 60–90 s | Elección + comprobación de HAProxy (3 s × 3) + reconexión del control plane |

Para perder menos, activa la réplica síncrona en Patroni, a cambio de más latencia o menos disponibilidad. Consulta la [documentación de Patroni](https://patroni.readthedocs.io/en/latest/replication_modes.html).

## Prueba manual

1. Busca el primario: `curl -s http://127.0.0.1:8008/patroni | jq .role` (y `:8009`).
2. Inserta una fila de prueba a través de HAProxy (`5435`).
3. Mata el primario (`docker kill`). Para un simulacro también vale `docker stop`.
4. Espera a que el otro diga `master` o `primary` y a que `psql` responda en `5435`.
   Las carpetas de datos deben tener el modo `0700`; si no, Postgres no acepta el ascenso.
5. Lee la fila: debe seguir ahí, dentro del RPO.
6. Comprueba `/healthz` y una llamada que use la base de datos (por ejemplo `GetBootstrapStatus`).

## Prueba automática

```bash
./test/patroni/failover.sh
# NORIX_PATRONI_KEEP=1 deja todo arrancado
# SKIP_PATRONI_FAILOVER=1 salta el trabajo de CI
```

El script compila el control plane, migra a través de HAProxy, para el primario y comprueba la fila y la reconexión.

## Varios paneles

Dos o más paneles pueden usar la misma base de datos, detrás de un proxy que envía cada petición a uno que responde. Todos necesitan el mismo `NORIX_BUILD_SECRETS_KEY`. Uno hace el trabajo periódico, y otro lo toma cuando ese se para.

Cada nodo está conectado a un panel. Para los sandboxes, pon además en cada uno cómo llegan a él los otros, por una red privada:

```
NORIX_PANEL_ADDRESS=http://10.0.0.2:8080
```

- Un comando, un archivo, una terminal o un puerto que llega a otro panel pasa por el que tiene el nodo. Los paneles demuestran quiénes son con la clave de la instalación, y cada prueba vale para una llamada y un minuto. Sin HTTPS en esta dirección, lo que pasa entre ellos se puede leer en esa red.
- Cuando se pierde un panel, sus nodos se conectan de nuevo en unos segundos a los que quedan. Los sandboxes y sus programas siguen, y mientras tanto no responden. Los comandos que estaban en marcha en ese momento se cortan; las terminales de la CLI vuelven solas.
- Los nodos no vuelven todos a la vez.

La CI para uno de dos paneles con un sandbox trabajando (`test/smoke/sandboxes.sh`). Nadie lo ha probado todavía en servidores propios.

## En producción

- Usa un Postgres gestionado con alta disponibilidad, salvo que sepas operar Patroni y etcd.
- Conecta las aplicaciones, también Norix, a una **dirección que siga al primario**. Nunca escribas la de una réplica concreta.
- La alta disponibilidad no sustituye a los backups ([S7_OPERATIONS](./S7_OPERATIONS.es.md)).
