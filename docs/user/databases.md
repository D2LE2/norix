# Databases

**Databases** manages **app database instances** (Postgres, MySQL, Redis) that Norix runs as containers on a worker node.

## Create

1. Open **Databases** → **New database**
2. Pick project + engine + name
3. Status starts as `provisioning` until the agent creates the container
4. The detail page shows **provisioning progress** (queued → assigned → starting) and polls until `ready` or `failed`
5. When `ready`, copy the **connection URI** (password shown as `******` in the UI)
6. On failure, the detail page shows **last error** from the agent

Credentials are encrypted at rest (`NORIX_BUILD_SECRETS_KEY`). Data lives in a **named Docker volume** on the assigned node (`norix-mdb-<id>-data`) — not replicated across nodes.

## Network access

A new database only accepts connections from the same machine (`127.0.0.1`). Docker publishes ports past `ufw`, so an open database would be reachable from the internet.

To use another address, such as the private address of the node in your mesh, set `NORIX_MANAGED_DB_BIND` in `agent.env` and restart the agent. `0.0.0.0` accepts connections from everywhere. The setting applies to containers created after the change.

**Databases created before this version keep listening on all interfaces**, because closing them needs a restart. The agent logs a warning for each one. To close one, remove its container on the node: the agent creates it again in a few seconds, with the same data and port.

```bash
docker ps --filter label=norix.managed_database_id   # 0.0.0.0:… means open
docker stop norix-mdb-<id> && docker rm norix-mdb-<id>   # never add -v
```

If an app connects through the address of the node, it stops working when you close the database. Set `NORIX_MANAGED_DB_BIND` first.

## Delete

Owner/admin (mutator roles) can **Delete** from the database detail page (AlertDialog confirm). Norix marks the row `deleting`, asks the agent to `stop` (remove) the container, then purges the API record. The named Docker volume may remain on the node until cleaned up manually.

## Engines

| Engine | Image | Port |
|---|---|---|
| PostgreSQL | `postgres:16-alpine` | published host port → 5432 |
| MySQL | `mysql:8.4` | → 3306 |
| Redis | `redis:7-alpine` | → 6379 |

MongoDB catalog entry exists but is **not** provisioned yet.

## Backups

> **Do not rely on these backups yet.** If the dump fails, Norix can save an empty file and report success, and a restore may do nothing ([#511](https://github.com/D2LE2/norix/issues/511)). Until it is fixed, make your own dump on the node and check it.

Use **Backup** on a ready instance. The control plane runs `docker exec` dump tools against the managed container (`pg_dump` / `mysqldump` / Redis SAVE). Artifacts land under `NORIX_BACKUP_DIR` (or the volume backups path) and can upload to S3 when configured.

## Ops tips

1. Prefer one writable replica node; drain warns for stateful app volumes — managed DBs are similarly node-local.
2. Known problem: the URI shown has the password hidden and points to `127.0.0.1`, so an app can't connect with it ([#512](https://github.com/D2LE2/norix/issues/512)).
3. Control-plane Postgres (install docs) is separate from these app databases.
4. List and detail use the same status strings (`provisioning` / `ready` / `failed` / `deleting`).
