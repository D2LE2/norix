# Release history and going back to a version

Norix keeps a copy of each version of an app: the first one, and one more for every deploy. A copy has the image, the variables, the port, and the processor and memory limits. It does not have the probes, the volumes or the number of replicas.

When an update fails, the app page says whether the previous version is still running, and lists the last three deployments.

## In the panel

1. Open the app → **Deployments**. The newest is at the top. The version that answers says **In use**.
2. Choose a version that worked → **Go back to this version** → confirm.

Norix deploys that version again, with the same [update without downtime](./rolling-updates.md). The values of the variables are never shown, but they come back too.

> - Rolling back does not undo changes in your data. If the new version changed the tables of a database, restore a [backup](./databases.md#backups).
> - Use a different tag or a digest (`@sha256:…`) for each version. If you reuse a tag such as `latest`, the old image may not be there any more.

## API

- `WorkloadService.ListWorkloadReleases`: the history. `limit` is optional.
- `WorkloadService.RollbackWorkload`: `workload_id` and `release_id`. It needs the owner or admin role.

## Settings of the panel

| Variable | Default | Meaning |
|---|---|---|
| `NORIX_RELEASE_RETENTION` | `10` | Versions kept for each app, from 1 to 100. The oldest ones are deleted |
| `NORIX_AUTO_ROLLBACK` | off | With `1`, a deploy that fails goes back to the previous version by itself. It does it once: a failed going back to a version does not start another one |
