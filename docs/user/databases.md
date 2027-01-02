# Databases

**Databases** manages **app database instances** (PostgreSQL, MySQL, MariaDB, Redis) that Norix runs as containers on a worker node. CI does the whole cycle with the four engines on amd64 and on arm64.

## Create

1. Open **Databases** → **New database**
2. Choose the project, the environment and the engine, and write a name. Automatic backups start on, every day at 3:00 (UTC): you can change them here. In **More options**, the most memory that it can use: 512 MB
3. The page of the database says what Norix is doing. If it fails, it says why
4. When it is running, [connect your app](#connect-an-app)

Credentials are encrypted at rest (`NORIX_BUILD_SECRETS_KEY`). Data lives in a **named Docker volume** on the assigned node (`norix-mdb-<id>-data`). A PostgreSQL database can also have [a live replica on another server](#a-live-replica-on-another-server).

## Connect an app

1. Open the database and select **Connect to an app** (owner or admin).
2. Choose the app. The variable is `DATABASE_URL`, or `REDIS_URL` for Redis: change it if your app uses another name.
3. Select **Connect and deploy**. Norix saves the address with its password in the app and deploys it.

If the app is on another node, Norix deploys it on the node of the database. An app with [volumes](./volumes.md) cannot move, so the page tells you before.

To use the address in another place, select **Copy the address**. Norix writes in the audit log who reads the password.

The app must be in the **same [environment](./environments-variables.md#environments)** and on the **same server** as the database. They share a private network, where the database has a fixed name (`norix-mdb-…`). Apps of other environments and projects are in other networks and cannot reach it.

- An app that was running before you updated Norix joins the network at its next deploy.
- If the app is on another server, use the address of the server of the database and its port, and set `NORIX_MANAGED_DB_BIND` (see [Network access](#network-access)).
- To connect from the server itself, use `127.0.0.1` and the port in **Settings**.

## What it uses

Its summary shows the processor and the memory of the last hour, [as the one of an app](projects-workloads.md#what-it-uses).

### Its memory

A new one from the panel can use 512 MB at most, so it cannot leave your apps without memory. One from before, or from the API, the CLI, Terraform or a ready-made service, has no limit until you set it: its summary says so, with **Set a limit**.

- Change it in **Settings**, or with `norix databases memory shop 1024`. `none` removes it. **The database does not stop.** Its replica gets the same limit
- Norix refuses a limit that leaves less than a tenth free, because the database would start again
- At 90 % of the limit, its summary says that it has little memory left. If it reaches the limit, it starts again
- Redis uses 80 % of it for your data. Full, it refuses new data and never deletes what it has
- The limit is reserved memory: it counts when Norix chooses a server for an app, and in the quota of the team
- The agent of the server has to be 1.0.0 or later. If it is older, the panel says so and the database goes on without a limit

## Network access

From outside its environment, a new database only accepts connections from the same machine (`127.0.0.1`), on the port shown in **Settings**. Docker publishes ports past `ufw`, so an open database would be reachable from the internet.

To use another address, such as the private address of the node in your private network, set `NORIX_MANAGED_DB_BIND` in `agent.env` and restart the agent. `0.0.0.0` accepts connections from everywhere. The setting applies to containers created after the change.

**Databases created before this version keep listening on all interfaces**, because closing them needs a restart. The agent logs a warning for each one. To close one, remove its container on the node: the agent creates it again in a few seconds, with the same data and port.

```bash
docker ps --filter label=norix.managed_database_id   # 0.0.0.0:… means open
docker stop norix-mdb-<id> && docker rm norix-mdb-<id>   # never add -v
```

If an app connects through the address of the node, it stops working when you close the database. Set `NORIX_MANAGED_DB_BIND` first.

## Delete

Owner/admin (mutator roles) can delete it in **Settings**, with its name to confirm. Norix marks the row `deleting`, asks the agent to `stop` (remove) the container, then purges the API record. The backups and the Docker volume with the data stay on the server, and the copies in S3 too, until you remove them.

## Engines

| Engine | Image | Port |
|---|---|---|
| PostgreSQL | `postgres:16-alpine` | published host port → 5432 |
| MySQL | `mysql:8.4` | → 3306 |
| MariaDB | `mariadb:11.8` | → 3306 |
| Redis | `redis:7-alpine` | → 6379 |

**MySQL or MariaDB?** Use the one that your app asks for. If it accepts both, MariaDB needs less memory: 92 MiB with an empty database, and MySQL 425 MiB (measured on 2026-12-31, with 4 cores). They are not the same program, and a backup of one is not for the other. The address of both starts with `mysql://`, which is what most libraries read.

Norix does not create MongoDB databases. You can run one as an app or in a [Compose stack](./compose-stacks.md).

## Backups

Open the database → **Backups** → **Back up now**. The page shows when it ends, its size, or why it failed.

- The agent makes the backup on the server of the database, with the tool of each engine (`pg_dump`, `mysqldump`, `mariadb-dump`, `redis-cli --rdb`).
- A backup has the data of the database, and not the users that you or an app create in PostgreSQL, MySQL or MariaDB. In the same server they are still there after a restore. In a new one, create them again, or use the user that Norix gives.
- The file counts as a backup only after a check. PostgreSQL reads all of it, Redis checks its checksum, and for MySQL and MariaDB Norix looks for the line that `mysqldump` writes at the end.
- The files are in `db-backups/` inside the working directory of the agent (`NORIX_AGENT_WORKDIR`), and only the user of the agent can read them. **A file on the same server does not protect you if you lose the server**, so [save them outside too](./ops.md#where-they-are-saved).

### Automatic backups

The panel gives a new database one backup every day, if you do not choose another schedule. Select **Change the schedule** to back it up every hour, day or week. Times are in UTC, and the form also shows your local time. With the API (`SetManagedDatabaseBackups`) you can use any schedule of five fields, as in `crontab`.

- Norix keeps the last automatic backups, 7 unless you change it (1 to 100). It deletes the older ones after the next good backup, on the server and in S3.
- A failed backup never deletes a good one.
- If the panel was off at that time, it makes one backup when it returns. If another backup or a restore is running, it waits.
- When an automatic backup fails, the page says why and Norix sends the notification `backup.failed` ([notifications](./ops.md)). Channels that you already had for failures get it too.
- Without a schedule, nothing is deleted.

### Delete a backup

Backups that you make by hand stay until you select **Delete**. The file goes from the server and from S3. If the server is not connected, it goes when it returns.

The servers need the same version of the agent as the panel. An older agent makes the backups but does not delete the old files.

### Copy to S3

Choose the place in **Backups** → **Where they are saved** ([how](./ops.md#where-they-are-saved)). It is one place for all the backups. The agent never gets the keys: it gets a URL that is valid for one file.

You can also set it with these variables of the server of the panel. The place that you choose in the panel wins over them.

| Variable | Value |
|---|---|
| `NORIX_BACKUP_S3_BUCKET` | Name of the bucket |
| `NORIX_BACKUP_S3_ACCESS_KEY_ID`, `NORIX_BACKUP_S3_SECRET_ACCESS_KEY` | Keys that can read, write and delete in it (`s3:GetObject`, `s3:PutObject`, `s3:DeleteObject`) |
| `NORIX_BACKUP_S3_REGION` | `us-east-1` if empty |
| `NORIX_BACKUP_S3_ENDPOINT` | For other services that are compatible with S3. The servers must reach it |

Each file is one upload, and S3 accepts up to 5 GB that way.

## Restore

Select **Restore** next to a backup. What was saved after that backup is lost, so make another one first if you need it.

| Engine | During the restore | If it fails |
|---|---|---|
| PostgreSQL | The database keeps running | Nothing changes: it is one transaction |
| MySQL, MariaDB | The database keeps running, and apps can see it half restored | Norix puts back a copy it makes before starting |
| Redis | It stops for some seconds | Norix puts back the previous data |

In PostgreSQL, MySQL and MariaDB, tables created after the backup stay. If one of them depends on a table of the backup, PostgreSQL refuses the restore and says which one.

### Backups made before 1.0.0-rc.1

Norix does not offer them. They could be empty files that looked like good backups ([#511](https://github.com/D2LE2/norix/issues/511)). They are still in `NORIX_BACKUP_DIR`, on the server of the panel. **Make a new backup after you update.**

## A live replica on another server

A PostgreSQL database can have a **replica**: a second copy on another server that receives each change as it happens. If you lose the server of the main one, the replica takes its place, and you lose seconds instead of going back to the last backup.

**It does not replace the backups.** If somebody deletes a table by mistake, the replica deletes it too.

You need two servers in the [private network](./network.md#private-network-wireguard-48).

1. Open the database, go to **Replica** and select **Add a replica** (owner or admin).
2. Choose the node. Norix proposes the one with more free disk.
3. Wait until it says **Up to date**. The page always says until which moment the replica has everything.

With the CLI:

```bash
norix databases replica add shop               # or --node NAME to choose the server
norix databases show shop                      # how far the replica is
```

The main database does not stop or restart. The first copy can take a while if there is a lot of data.

### Make the replica the main one

Select **Make it the main one**. Before anything changes, Norix says which apps go with the database and which ones cannot. If the node of the main one does not answer, a red notice says so on the page of the database, with the same button. With the CLI:

```bash
norix databases replica promote shop           # says what would happen
norix databases replica promote shop --yes
```

- **Both servers work** (you want to empty one, for example): the database stops for some seconds, the replica receives the last data, and it takes its place. **Nothing is lost.** If the replica lacks something, the main one starts again and Norix says why.
- **The server of the main one does not answer**: Norix says until which moment the replica has everything. What was written later can be lost. In the panel you have to confirm it and write the name of the database; in the CLI, add `--primary-is-lost`. Do it only if that server is off or you have lost it. If it only has no network, its apps can still write there, and that data does not reach the new one.

The address of the database does not change. In less than a minute, Norix deploys on the new server the apps that have that address in their variables. Apps with volumes and Compose apps cannot move alone: the page of the database and `norix databases show` say which ones.

### When the old server returns

Norix stops its old database, and it does not accept data again. Its data stays in the volume that the page of the database names, under **The main one before**, in case you need something from the last seconds. To have a replica again, select **Add a replica** there: it can be on that same server. When you do not need the old data, delete the volume there with `docker volume rm NAME`.

If you delete that server from Norix before it returns, Norix cannot tell it anything: turn it off for good.

### After restoring the panel

If you [restore the panel](./ops.md#restore) from a copy made **before** a change of the main database, that copy says that the old one is still the main one. The servers remember the last change and do not go back: they leave the database as it is, and its page says so.

1. Look at which server has the good data: `docker ps --filter label=norix.managed_database_id` says where it runs.
2. Make a copy of it with `pg_dump`.
3. On the server that the panel shows for the database, delete `database-orders.json` in the working directory of the agent, and restart the agent. The database starts there with its old data.
4. Restore your copy in it, and stop the container of the other server.

### What to know

- If the replica stops, the main one keeps up to **2 GB** of changes for it. After that the replica cannot continue: remove it and add it again.
- When a replica is 5 minutes without new data, Norix sends the notification `replica.late` ([notifications](./ops.md#project-notifications)).
- While it has a replica, Docker does not start the main database by itself after a restart of the server: the agent does it, when it reaches the panel. So an old main one can never come back alone.
- The copy is always encrypted, with a user that can only copy, and the port only exists in the private network. If the server of the main one has a firewall, let that network in: `ufw allow in on wg-norix`.
- Backups that are only on the old server stay there. [Save them outside](./ops.md#where-they-are-saved).
- To delete the database, remove its replica first, in **Replica** or with `norix databases replica rm shop --yes`. It also gives up a change that is half done; the main one starts again when the server of the replica confirms that it stopped. If that server is lost, delete it in **Nodes**.
- Update the agents of both servers first.

## Ops tips

1. Prefer one writable replica node; emptying the node warns for stateful app volumes — managed DBs are similarly node-local, unless they have a [replica](#a-live-replica-on-another-server).
2. Panel Postgres (install docs) is separate from these app databases.
3. List and detail use the same status strings (`provisioning` / `ready` / `failed` / `deleting`).
