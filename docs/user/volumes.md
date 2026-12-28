# Persistent volumes

Apps can declare **named Docker volumes**. Data lives on the **pinned worker node** (not replicated across the cluster).

## Configure (UI)

When you create an app, or in the app → **Volumes**: **Add volume**, then a name (`data`) and a mount path (`/var/lib/app`). In **Volumes**, choose **Save and deploy** to apply the change.

A read-only volume needs the API (`read_only: true`); the panel keeps that value. Names: `[a-zA-Z0-9._-]`, max 63. Mount paths must be clean absolute paths (not `/`).

The same page has a table with the last backup of each volume, and why it failed if it did. **Back up** makes a [backup](#backups). **Delete data** asks for the name of the volume and deletes the Docker volume on the node. Both need an app that is already on a node.

## Behaviour

| Topic | Limit |
|---|---|
| Placement | Scheduler **pins** all replicas with volumes to the first placed node |
| Empty the node | Warns naming stateful apps; data is **not** auto-moved |
| Orphan reschedule | Stateful replicas are **not** moved when a node disappears |
| Backup | To S3, or to a file on that node: see [Backups](#backups) |
| Delete app | Does **not** delete Docker volumes — use explicit **Delete** on the volume |
| Rolling updates | Prefer **recreate** when mounts are R/W (surge can share the same volume) |

Docker volume name pattern: `norix-wv-<12hex>-<logical>`.

## Backups

A backup holds all the files of one volume, with their owner and permissions. With [S3 set up in the panel](./databases.md#copy-to-s3) it goes there in parts, without a copy on the server, up to 156 GiB. Without S3 it stays on the server, in `volume-backups/` inside the working directory of the agent (`NORIX_AGENT_WORKDIR`). **A file on the same server does not protect you if you lose the server.**

The app keeps running, so a file that changes during the backup can be saved half written. For a database, use a [managed database](./databases.md): its backups do not have that problem.

The panel makes a backup when you choose **Back up** in **Volumes**. The rest is in the terminal, or in the API:

```bash
norix volume ls --workload-id "$APP"                                              # backups, restores and schedules
norix volume backup --workload-id "$APP" --volume data
norix volume schedule --workload-id "$APP" --volume data --cron "0 3 * * *" --keep 7  # every day at 3:00 UTC
norix volume schedule --workload-id "$APP" --volume data --off
norix volume delete-backup --workload-id "$APP" --backup "$BACKUP" --yes
```

- `--keep` says how many automatic backups stay (1 to 100, 7 by default). The older ones go after the next good one. A failed backup never deletes a good one, and the ones that you make by hand stay until you delete them.
- When an automatic backup fails, Norix sends the notification `backup.failed` ([notifications](./ops.md)).
- One backup or restore at a time for each app.

### Restore

```bash
norix stop --workload-id "$APP"
norix volume restore --workload-id "$APP" --volume data --backup "$BACKUP" --yes   # replaces the current files
norix volume restore --workload-id "$APP" --volume data-old --backup "$BACKUP" --new # to look at it first
```

- To replace the files, the app must be stopped. What was saved after the backup is lost, so make another one first if you need it.
- Norix checks the checksum before it changes anything. If the file is damaged or the download fails, the volume stays as it was. It needs free space for both copies.
- With `--new`, the app does not change. To use the files, add a volume with that name to the app.

### You lost the server

The volumes of an app do not move to another server, but its backups in S3 do. Create the app again on another server, with the same volumes. Deploy it once, stop it, and restore the backup of the old app in it: `--workload-id` is the new app, and `--backup` is an id of `norix volume ls` of the old one. **Do it before you delete the old app**: Norix forgets its backups with it, although the files stay in S3.

The servers need the same version of the agent as the panel.

## What survives

| | Agent / panel restart | Stop + Start | Restart, new spec or `docker rm` | Delete app |
|---|---|---|---|---|
| Named volume (`norix-wv-…`) | Kept | Kept | Kept | Kept |
| Files written elsewhere in the container | Kept | Kept if the spec did not change | **Lost** | **Lost** |

## Ops tips

1. Prefer **replica_count = 1** for writable state.
2. Back up before you empty the node / node replacement.
3. See also [Rolling updates](./rolling-updates.md) and [Nodes & agents](./nodes-agents.md).
