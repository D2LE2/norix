# Ops & backups

> A backup holds the whole panel database. Only the **owner** and **admin** roles can create, download or restore one; members only see the list.
>
> `GET /metrics` (Prometheus format) needs a [personal access token](access.md): `Authorization: Bearer <token>`. It returns the metrics of the token's organization. The objectives and alerts for your Prometheus are in [Service objectives](../runbooks/SLO.md).

**Backups** (`/ops`) has the backups of the panel: users, projects, apps and their settings. It does not have the data of your databases or volumes.

- **Create a backup** saves a file in the folder of `NORIX_BACKUP_DIR`, on the server of the panel. If it fails, the list says why.
- **Download** gives you that file. Keep one in another place: if you lose the server, you lose the backups that are on it. To take one every day, and to put it on a new server: [The server of the panel is lost](../runbooks/DISASTER_RECOVERY.md).
- **Restore** takes the panel back to that moment. You type a word to confirm it.

## Where they are saved

Until you choose a place outside, each backup is on the same server as its data. In **Backups** → **Where they are saved**, choose **Save them outside too**. One place is enough for the panel, the databases and the volumes.

1. In your service (Cloudflare R2, Amazon S3, Backblaze B2 or another one that works like S3) create a bucket that is **not public**, and a key that can read, write and delete files only in it.
2. Write the bucket, the address, the id of the key and the secret key. The address does not have the name of the bucket:

| Service | Address |
|---|---|
| Cloudflare R2 | `https://<account id>.r2.cloudflarestorage.com` |
| Amazon S3 | `https://s3.<region>.amazonaws.com` |
| Backblaze B2 | `https://s3.<region>.backblazeb2.com` |
| Another one | The one it shows. The panel and the nodes must reach it |

3. **Check and save** writes, reads and deletes a small file. If something is wrong, the page says what and nothing changes.

- The secret key is saved encrypted with `NORIX_BUILD_SECRETS_KEY`, and nobody can read it again in the panel or the API. The nodes never get it.
- Only the owner and admins can change it. The others see which place it is.
- The backups that you already have stay where they are, also when you change the place later. Norix keeps the key of the previous place to restore and delete them.
- **Check** tries it again. A panel that is configured with [`NORIX_BACKUP_S3_…`](./databases.md#copy-to-s3) keeps working, and the page says so.
- With the API: `GET` and `PUT /api/ops/destination`, and `POST /api/ops/destination/check`.

A backup of the panel also stays on its server. If it cannot go outside, the backup is still good and the list says why it is only there. In the bucket it is in `norix/managed/panel/`. Before a restore, Norix checks that the file is the one that it saved. On a new server there is nothing to compare it with, so use only a file that you trust: a backup of the panel can run commands on the server that restores it.

What failed is in **Metrics**.

Set `NORIX_PG_DOCKER` if Postgres runs in a container whose name is not `norix-postgres` / `norix-postgres-1`. Prefer `MIGRATION_DATABASE_URL` (superuser) for restore so `DROP SCHEMA` succeeds.

## The three kinds of backup

| What | Where you make it | What it holds |
|---|---|---|
| The panel | **Backups** (`/ops`) | Users, projects, configuration and secrets of the panel. Not the data of your apps |
| A database that Norix created | The page of the database ([Databases](./databases.md#backups)) | The data of that database |
| A volume of an app | **Backups** in the menu of the app ([Volumes](./volumes.md#backups)) | The files of that volume |

They do not replace each other. Restoring the panel does not change your databases or volumes, but the panel forgets everything created after that backup. To recover the secrets you also need the same `NORIX_BUILD_SECRETS_KEY`, which is not in the backup.

## Project notifications

**Notifications** in the menu says where Norix writes when something fails. **Add a destination** asks where, the link or address, and when. It sends a test message at once, and **Test** sends another one at any time.

A destination tells about **every project**, also the ones that you create later, or about one of them. If a message does not arrive, the list says why.

| Kind | What it asks for | How to get it |
|---|---|---|
| `slack` | Link of an incoming webhook | In Slack: Apps, Incoming Webhooks, Add to Slack |
| `discord` | Link of a webhook | Settings of the channel, Integrations, Webhooks |
| `telegram` | Token of a bot, and the chat | Write `/newbot` to @BotFather. Add the bot to the chat, and use the `@name` of the channel or the number of the chat |
| `email` | Address | The panel needs a mail server: see below |
| `webhook` | HTTPS address | Another program: it receives a JSON body with the fields of the event |

Email needs a mail server. Add these variables to the settings of the panel (`/etc/norix/control-plane.env`, or `/data/norix/source/.env` with Docker) and start it again:

```bash
NORIX_SMTP_ADDR=smtp.example.com:587
NORIX_SMTP_FROM=norix@example.com
NORIX_SMTP_USER=norix@example.com   # if the server asks for it
NORIX_SMTP_PASSWORD=...
```

Events: `export.late` (the [logs](./log-drains.md) or the [audit log](./audit-export.md) have not arrived outside for 15 minutes), `replica.late` (the [replica of a database](./databases.md#a-live-replica-on-another-server) has no new data for 5 minutes), `deploy.failed`, `node.down`, `node.disk_low` ([the disk of a node](#the-disk-of-each-node)), `backup.failed` (an [automatic backup of a database](./databases.md#automatic-backups)), `job.failed` (a [scheduled job](./cron-jobs.md)), `wake.failed` (an [app that sleeps without visits](./idle-apps.md#if-it-does-not-wake-up) did not wake up), `sandbox.waits` (a sandbox [waits for a person](./sandbox-approvals.md)), `sandbox.changed` (a sandbox [changed its state](./sandboxes.md#while-it-happens); there can be many, so nobody gets them without choosing them) and `deploy.succeeded`. The panel stores the message in the same transaction as the event, and tries up to 6 times, waiting longer each time. The links and tokens are encrypted; the API only returns the host, the address or the chat.

With the API: `ProjectService.UpsertNotificationChannel` without `project_id` is for every project, the target of Telegram is `<token> <chat>`, and `TestNotificationChannel` sends a test.

Webhook URLs go through the same checks as Git clone URLs, and Norix checks the address again when it connects. A private address needs `NORIX_GIT_SSRF_ALLOWLIST`. The global `NORIX_ALERT_WEBHOOK_URL` still exists for the alerts of the whole panel.

## Recommended habit

1. Backup before upgrades ([`UPDATE_AND_UNINSTALL.md`](../UPDATE_AND_UNINSTALL.md))
2. Verify `/healthz` and `/status` after changes
3. Confirm agents connected and versions match

Operators can also use `scripts/backup-postgres.sh` / host `pg_dump` for the panel database.

## The disk of each node

Each deployment leaves an image on its node. Every node with Docker says how much space is free where Docker keeps its data, and can remove the images that nobody needs (#732). Update the agents: an older one does neither, and never gives a false warning.

**The warning.** Below 15 % of free space, Norix sends `node.disk_low` to the [notifications](#project-notifications). Below 5 % it sends an urgent one. Each one comes once, and again only after the disk had 5 points more than the limit.

**In the panel.** Home says first which node has little space. The page of the node shows what fills its disk, turns the automatic cleanup on or off, and **Free up space** shows the exact list before it removes anything.

**The cleanup** is yours to start. Norix removes nothing on its own until you turn it on for that node.

**What goes:** the images that Norix built or downloaded and that no app, saved version, scheduled job, unfinished build or container uses, running or stopped. And the oldest part of the build cache, when it passes 10 GB. The cache belongs to the Docker of the node, so it also has the builds that you make by hand there; Norix only limits it on a node where it builds.

**What stays, always:**

- The volumes.
- The images that Norix did not build or download, and the ones that the agent downloaded before this version.
- The [versions that you can go back to](./releases-rollback.md), because an image that Norix built may only be on that node.
- What was used in the last hour, and everything while the node has no connection to the panel.
- The images of Compose apps, and everything on nodes with nerdctl.

```bash
norix nodes clean <node> --dry-run        # only the list
norix nodes clean <node> --yes            # removes exactly that list
norix nodes clean <node> --automatic on   # from now on, on its own; off stops it
```

The automatic one runs once a day, and up to once an hour while the disk is almost full.

The size in the list is the most that it can free, because the images share parts. The API also has `frees_bytes`, what only that image has: removing it frees at least that.

**What fills the disk.** The agent measures it when it starts, every six hours and after each cleanup: the volumes of the apps and databases, the images that stay, and what a cleanup would free. It is approximate, and the images of Compose apps count as the rest of the server.

| Variable of the panel | Default | Meaning |
|---|---|---|
| `NORIX_BUILD_CACHE_MB` | `10240` | Limit of the build cache. `0`: no limit |
| `NORIX_DISK_LOW_PERCENT` | `15` | Free space for the warning, and to clean before the next day |
| `NORIX_DISK_CRITICAL_PERCENT` | `5` | Free space for the urgent warning |

With the API: `AgentService.CleanNodeImages` with `list_only`, then `GetNodeImageCleanup` until it is `done`, and `CleanNodeImages` with the `list_id` of that list, which is valid for one hour. `SetNodeImageCleanup` turns on the automatic one. `ListNodeImageCleanups` has the last ones, also the automatic ones. The nodes of `ListNodes` and `GET /api/metrics` have the total, the free space and the warning; `ListNodes` also has `disk_use`, what fills the disk. A cleanup that a person started is in `GET /api/tasks` until it ends.

## Log retention

The panel leader prunes `workload_logs`, `build_logs`, and `log_segments` about every 20 seconds. Each table is cut by age, by number of lines, and by total bytes. The app page states these defaults above the log panels. An image deploy has runtime logs only; build logs appear after a git build. Defaults:

| Variable | Default | Meaning |
|---|---|---|
| `NORIX_LOG_RETENTION_DAYS` | `14` | Drop rows older than this. `0` disables age prune. |
| `NORIX_WORKLOAD_LOG_MAX_LINES` | `500` | Newest lines kept per app. |
| `NORIX_BUILD_LOG_MAX_LINES` | `800` | Newest lines kept per build. |
| `NORIX_LOG_SEGMENT_MAX_LINES` | `5000` | Newest segment rows kept per organization. |
| `NORIX_LOG_RETENTION_BYTES` | `33554432` (32 MiB) | Newest bytes kept per app. `0` disables the byte cap. |
| `NORIX_BUILD_LOG_RETENTION_BYTES` | `33554432` | Newest bytes kept per build. |
| `NORIX_LOG_SEGMENT_RETENTION_BYTES` | `67108864` (64 MiB) | Newest bytes kept per organization. |

A non-numeric value falls back to the default. Line caps clamp into their allowed range. Byte values outside 0–10 GiB fall back to the default. The line cap also applies when the agent reports logs, so a burst cannot wait for the next prune. Restart the panel after changing these variables.

## Restore

The list of backups does not go back: the newer ones stay, so you can return to them. If a restore fails, the panel does not change and you can try the same backup again.

Restore replaces the `public` schema of the panel database with the dump. A plain `pg_dump` only contains `CREATE` statements, so loading it into a database that already has `alert_events` fails with `relation already exists` (psql exit 3).

The panel now dumps with `--clean --if-exists` and, before `psql -f`, disconnects other sessions and runs `DROP SCHEMA public CASCADE`. It all happens in one transaction: if the restore fails, the database stays as it was. You do not need to restart the panel. Old dump files (without `DROP`) restore the same way. So do the ones of `pg_dump` 17 and newer, although the server is PostgreSQL 16.
