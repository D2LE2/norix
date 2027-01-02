# CLI (`norix`)

The Norix CLI is written in **Rust** ([ADR-005](../adr/ADR-005-rust-cli.md)). It calls the same Connect API as the dashboard.

## Install

From a release asset (`norix-cli-linux-amd64` or `arm64`):

```bash
TAG=v1.0.0-rc.1
ARCH=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/norix-cli-linux-${ARCH}"
curl -fsSLO "https://github.com/D2LE2/norix/releases/download/${TAG}/SHA256SUMS"
sha256sum -c SHA256SUMS --ignore-missing && sudo install -m 755 "norix-cli-linux-${ARCH}" /usr/local/bin/norix
```

Or build it from source:

```bash
cd cli && cargo build --release
sudo install -m 755 target/release/norix /usr/local/bin/norix
```

## Quick start

Create a personal access token (PAT) in the dashboard first, as recommended in [Access & teams](./access.md#personal-access-tokens), and log in with it. `norix login` stores the token in `~/.norix/token`; you can also pass `--token` or set `NORIX_TOKEN` on every call.

```bash
export NORIX_API=https://norix.example.com   # control plane base URL, no /api suffix
export NORIX_PAT='norix_pat_…'                # never commit or paste real tokens
norix login --token "$NORIX_PAT"
norix health
norix projects list --output json
norix nodes
norix deploy --project "$PROJECT_ID" --name web --image nginx:alpine --port 80
norix logs --workload-id "$WORKLOAD_ID" --follow
norix rollback --workload-id "$WORKLOAD_ID"   # previous release
```

To put a new image in an app that exists, use its id. Without `--port` it keeps the port it has:

```bash
norix deploy --project "$PROJECT_ID" --name web --workload-id "$WORKLOAD_ID" --image nginx:1.27-alpine
```

An app that deploys from Git does not accept `--image`.

## Commands

Global options: `--api` (env `NORIX_API`, default `http://127.0.0.1:8080`), `--token` (env `NORIX_TOKEN`, falls back to `~/.norix/token`) and `--output text|json`. Run `norix <command> --help` for every flag.

| Command | What it does |
|---|---|
| `norix health` | Calls `GET /healthz` on the panel. |
| `norix login --token <PAT>` | Saves the token to `~/.norix/token` (mode `0600`). |
| `norix projects list` | Lists the projects you can see. |
| `norix workloads list --project <id>` | Lists the apps of a project. |
| `norix deploy --project <id> --name <name> [--image <ref>] [--port <n>] [--workload-id <id>]` | Creates an app and deploys it, or deploys the one in `--workload-id`. A new one uses port 80 by default. |
| `norix stop --workload-id <id>` | Asks the agent to remove the container; the app row stays. |
| `norix logs --workload-id <id> [--tail 100] [--follow] [--interval 2]` | Prints the last runtime log lines; `--follow` (`-f`) keeps polling every `--interval` seconds. |
| `norix env --workload-id <id>` | Reveals plaintext environment variables (owner/admin; audited). |
| `norix domains --project <id>` | Lists the domains of a project. |
| `norix domain-proof [on\|off]` | Whether a new domain needs a code in its DNS before it opens. Only the owner changes it. See [Prove that a domain is yours](./domains.md#prove-that-a-domain-is-yours). |
| `norix nodes` | Lists the nodes, and says which ones are paused (`cordoned`) or being emptied (`draining`). |
| `norix nodes cordon <node>` / `uncordon <node>` | Pauses the node: it takes no new apps. Or uses it again. `<node>` is its name or its id. |
| `norix nodes drain <node>` / `undrain <node>` | Empties the node: its apps move to other nodes. Or stops doing it. It says what stays because it keeps data there. Sandboxes stay until their time ends; `--destroy-sandboxes` destroys them now, with their files. |
| `norix nodes clean <node>` | Shows the [images that nobody needs](./ops.md#the-disk-of-each-node) on the node. With `--yes` it removes them (owner/admin). |
| `norix nodes delete <node> --yes` | Removes an empty node (owner/admin). While the node still has something, it refuses and says what. |
| `norix cron ls\|run\|history\|logs` | Lists the scheduled jobs, runs one now, and shows how its runs ended and what they wrote. See [Scheduled jobs](./cron-jobs.md). |
| `norix drains ls\|add\|on\|off\|delete` | Sends the logs, the metrics and the traces of the apps, and the output of the sandboxes, to another place, and says what arrived. See [Logs outside of Norix](./log-drains.md). |
| `norix databases ls\|show\|memory`, `norix databases replica add\|rm\|promote` | The databases, and a live copy of a PostgreSQL one on another server. See [A live replica](./databases.md#a-live-replica-on-another-server). |
| `norix secrets ls\|vault\|aws\|check\|redeploy\|delete` | Connects Vault, OpenBao or AWS Secrets Manager, so a variable says where a secret is. See [Secrets from Vault or AWS](./external-secrets.md). |
| `norix audit ls\|add\|on\|off\|delete` | Sends the audit log to a SIEM or a bucket as it is written, and says what waits. See [Send the audit log to another system](./audit-export.md). |
| `norix identity show\|on\|off\|rotate` | Gives an app a token to enter AWS, Google Cloud or Vault without a saved key. See [Enter a cloud without saved keys](./workload-identity.md). |
| `norix idle on\|off\|wake --workload-id <id>` | Stops an app when nobody visits it, `--after 15m`, and wakes it with the next visit. See [Apps that stop without visits](./idle-apps.md). |
| `norix volume ls\|backup\|restore\|schedule\|delete-backup --workload-id <id>` | Backs up the volumes of an app, automatically too, and restores them. See [Volumes](./volumes.md#backups). |
| `norix releases --workload-id <id> [--limit 20]` | Lists the release history of an app. |
| `norix rollback --workload-id <id> [--release-id <id> \| --previous <n>]` | Rolls back to a specific release, or to the n-th previous release (`--previous` defaults to `1`). |
| `norix sandbox ls --project <id>` | Lists the sandboxes of a project. |
| `norix sandbox create --project <id> --name <name>` | Creates a sandbox that stays until its time ends. `--isolation`, `--idle`, `--allow`, `--env`, `--secret` and more: `--help`. |
| `norix sandbox exec --id <sandbox> -- <command…>` | Runs a command and shows its output while it runs. `<sandbox>` is its id or its name; `-i` sends what the command receives. |
| `norix sandbox shell --id <sandbox>` | Opens a terminal in it. If the connection is cut, it connects again. `--session <name>` gives it a name, to come back later. |
| `norix sandbox cp <from> <to>` | Copies a file: `cp data.csv lab:/root/`, or `cp lab:/root/out.csv .` |
| `norix sandbox ps\|logs\|signal --id <sandbox>` | Its programs in the background, from `exec --background`: the list, what they wrote, and how to end them. |
| `norix sandbox files --id <sandbox> [--stat\|--make-dir\|--rm [--recursive]] <path>` | Lists a directory, or looks at, makes or deletes one. |
| `norix sandbox stop\|start\|pause\|extend --id <sandbox>` | Its life. `start` also goes on with one that is paused. |
| `norix sandbox fork --id <sandbox> [--count <n>]` | More sandboxes like it, that start where it is now. |
| `norix sandbox egress\|ports\|credentials --id <sandbox>` | What it can reach, the addresses of its ports, and the keys that the node adds to its calls. |
| `norix sandbox snapshot create\|ls\|restore\|rm` | Copies: with `--memory`, also of its programs; with `--outside`, also out of the node. `restore <copy> --name <name>` makes a new sandbox. |
| `norix sandbox template build\|ls\|show\|rebuild\|rm` | What sandboxes start with. `rebuild` makes the next version with what the last one had. |
| `norix sandbox pool set\|ls` | Sandboxes that are started before you ask for them. |
| `norix sandbox volume create\|ls\|rm` | Files that stay when a sandbox ends. |
| `norix sandbox events\|destinations\|stats --id <sandbox>` | What happened, where it went, and what it uses now. |
| `norix sandbox usage [--days <n>] [--by project\|sandbox\|day]` | What the sandboxes used. |
| `norix sandbox limits`, `policy set\|ls\|requests\|approve\|refuse`, `place`, `agents` | The limits of the network, the rules of the organization, where a sandbox would start and why, and the coding agents. |
| `norix sandbox kill --id <sandbox>` | Destroys a sandbox, with its files. |
| `norix sandbox run --project <id> -- <command…>` | Creates a sandbox, runs the command, destroys it, and exits with the remote exit code. See [Sandboxes](./sandboxes.md). |
| `norix doctor [--ports 80,443,8080] [--domain <host>] [--disk-path /]` | Read-only check of this host's prerequisites; needs no token or panel. |
| `norix completions <shell>` | Prints shell completions. |

When something fails, the command prints one sentence on the error output and ends with the code `1`.

Shell completions:

```bash
norix completions bash > /etc/bash_completion.d/norix
```

The errors of the sandboxes end with a reason that does not change, for your scripts: `(failed_precondition, NO_NODE)`. [The reasons](./sandboxes.md#api).

## What only the panel can do

The CLI covers daily work and automation. For the rest, use the panel. The API has everything, with the same token.

| Area | CLI | Only in the panel |
|---|---|---|
| Apps | create from an image, deploy, stop, logs, versions, go back, backups of volumes | change the settings, delete, deploy from Git, Compose, templates |
| Variables | read those of an app | change them, shared variables |
| Domains | list | add, remove |
| Nodes | list, pause, empty, remove | add, change or revoke the credential, update the agent, terminal |
| Projects and environments | list projects | create, change, delete |
| Databases and backups | no | everything |
| Teams, access, metrics, alerts | no | everything |
| Sandboxes (beta) | everything | |

## Security notes

- Tokens in `~/.norix/token` use mode `0600`.
- `norix env` reveals secrets and is audited (owner/admin).
- Prefer HTTPS in production; loopback HTTP is fine for local labs.
