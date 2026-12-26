# Persistent volumes

Apps can declare **named Docker volumes**. Data lives on the **pinned worker node** (not replicated across the cluster).

## Configure (UI)

When you create an app, or in the app → **Volumes**: **Add volume**, then a name (`data`) and a mount path (`/var/lib/app`). In **Volumes**, choose **Save and deploy** to apply the change.

A read-only volume needs the API (`read_only: true`); the panel keeps that value. Names: `[a-zA-Z0-9._-]`, max 63. Mount paths must be clean absolute paths (not `/`).

The same page has a table with the last backup of each volume, and why it failed if it did. **Back up** makes a copy on the node. **Delete data** asks for the name of the volume and deletes the Docker volume on the node. Both need an app that is already on a node.

## Behaviour

| Topic | Limit |
|---|---|
| Placement | Scheduler **pins** all replicas with volumes to the first placed node |
| Empty the node | Warns naming stateful apps; data is **not** auto-moved |
| Orphan reschedule | Stateful replicas are **not** moved when a node disappears |
| Backup | Agent writes a tar under `/var/lib/norix/volume-backups` on that node |
| Delete app | Does **not** delete Docker volumes — use explicit **Delete** on the volume |
| Rolling updates | Prefer **recreate** when mounts are R/W (surge can share the same volume) |

Docker volume name pattern: `norix-wv-<12hex>-<logical>`.

## What survives

| | Agent / panel restart | Stop + Start | Restart, new spec or `docker rm` | Delete app |
|---|---|---|---|---|
| Named volume (`norix-wv-…`) | Kept | Kept | Kept | Kept |
| Files written elsewhere in the container | Kept | Kept if the spec did not change | **Lost** | **Lost** |

## Ops tips

1. Prefer **replica_count = 1** for writable state.
2. Back up before you empty the node / node replacement.
3. See also [Rolling updates](./rolling-updates.md) and [Nodes & agents](./nodes-agents.md).
