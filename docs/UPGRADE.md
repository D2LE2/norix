# Upgrade guide (N-1 → N)

[Español](./UPGRADE.es.md) · Commands for each installation mode, and how to uninstall: [`UPDATE_AND_UNINSTALL.md`](./UPDATE_AND_UNINSTALL.md).

Norix is tested to upgrade from the **previous published version**. If yours is older, upgrade one version at a time.

## Steps

1. **Read the [CHANGELOG](../CHANGELOG.md)**, above all the entries marked **Behaviour change**.
2. **Make a backup** in **Backups**, or with `scripts/backup-postgres.sh`, and copy it to another machine. Copy `NORIX_BUILD_SECRETS_KEY` too: without it, the variables of your applications cannot be read.
3. **Update the control plane** with the same command that installed it. It keeps your settings and your data. Your applications keep running.
4. **Check it**:

   ```bash
   curl -fsS "$NORIX_URL/healthz"
   curl -fsS "$NORIX_URL/status"   # "status":"operational" and the new version
   ```

5. **Update the agents** on the page of each node (**Update**), or on each server with `install-agent.sh --update --version vX.Y.Z`.
6. **Deploy one application** and open one domain with HTTPS.

## To 1.0.0

- **Push webhooks from before 1.0.0-rc.1 stop working.** Before you update, look at **Deploy on push** in the settings of each app: the ones marked as **Insecure** are old. Create a new one, change its address and its secret in GitHub, and revoke the old one. After the update they are marked as **Does not work**, and GitHub gets the answer `410`. See [Deploying](./user/deploying.md).

### Sandboxes

| What you have | What happens |
|---|---|
| A sandbox of before, on the server of the panel | It goes on, with its files, until its time ends |
| A new sandbox | It needs a node with the new agent. While a node has the agent of before, its applications work as always, and it takes no sandboxes: the panel says so |
| Sandboxes on a node, when you update from 1.0.0 | A container, and a micro-VM, go on while the panel and the agent change. A command that somebody is looking at is cut: a [program in the background](./user/sandboxes.md#programs-in-the-background) goes on if it is in a micro-VM |
| Volumes, copies of files, and templates of containers and gVisor | They stay |
| Memory: a paused sandbox, a copy with `--memory`, or a template of a micro-VM | It only starts with the same version of Cloud Hypervisor. When an update changes it, the changelog says so: before that update, resume what is paused and make a copy of only files of what you want to keep. If you forget, a paused sandbox gives an error the first time and starts with its files the second one; a copy with memory cannot be used again, and a template has to be built again |

Update the panel first and then the agents. The other way around is not tested.

## If something fails

| What you see | What to do |
|---|---|
| `permission denied` or `must be owner` during the migration | [`MIGRATION_PERMISSIONS.md`](./runbooks/MIGRATION_PERMISSIONS.md) |
| `Dirty database version` | The migration stopped halfway. Restore the backup and upgrade again |
| `/status` shows the previous version | The old process is still running. Restart the control plane |
| An agent stays on the previous version | See [`troubleshooting.md`](./user/troubleshooting.md) |

## Going back

The previous version does not know the new database schema, so **changing only the binary is not enough**:

1. Stop the control plane.
2. Restore the backup from step 2.
3. Install the previous version with `NORIX_REF=<previous tag>`.
4. Put the agents on the previous version.

What you changed after the backup is lost. The containers of your applications are not removed.

## How it is tested

The CI job **Upgrade smoke (N-1 → N)** runs [`scripts/ci-upgrade-smoke.sh`](../scripts/ci-upgrade-smoke.sh) on every change, and the control plane is not built if it fails:

1. Finds the newest published release and downloads its control plane and its agent.
2. Starts them, and creates an administrator, an application with a variable and two sandboxes.
3. Starts the current control plane on the same database, with the agent of before.
4. Checks the schema, `/status` and its version, the open session, the password, the application and the value of the variable, the node and the sandboxes.
5. Starts the current agent, and then both again: the sandboxes, a volume and a copy are there, the application never stopped, and nothing is left at the end.

You can run it on your machine. It needs Docker, Go, Rust, `jq` and `curl`:

```bash
scripts/ci-upgrade-smoke.sh
NORIX_UPGRADE_FROM=v1.0.0-rc.1 scripts/ci-upgrade-smoke.sh
```
