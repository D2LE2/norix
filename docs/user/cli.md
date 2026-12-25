# CLI (`norix`)

The Norix CLI is written in **Rust** ([ADR-005](../adr/ADR-005-rust-cli.md)). It calls the same Connect API as the dashboard.

## Install

From a release asset (`norix-cli-linux-amd64` or `arm64`):

```bash
TAG=v1.0.0-beta.5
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
| `norix health` | Calls `GET /healthz` on the control plane. |
| `norix login --token <PAT>` | Saves the token to `~/.norix/token` (mode `0600`). |
| `norix projects list` | Lists the projects you can see. |
| `norix workloads list --project <id>` | Lists the workloads of a project. |
| `norix deploy --project <id> --name <name> [--image <ref>] [--port <n>] [--workload-id <id>]` | Creates a workload and deploys it, or deploys the one in `--workload-id`. A new one uses port 80 by default. |
| `norix stop --workload-id <id>` | Asks the agent to remove the container; the workload row stays. |
| `norix logs --workload-id <id> [--tail 100] [--follow] [--interval 2]` | Prints the last runtime log lines; `--follow` (`-f`) keeps polling every `--interval` seconds. |
| `norix env --workload-id <id>` | Reveals plaintext environment variables (owner/admin; audited). |
| `norix domains --project <id>` | Lists the domains of a project. |
| `norix nodes` | Lists enrolled nodes. |
| `norix releases --workload-id <id> [--limit 20]` | Lists the release history of a workload. |
| `norix rollback --workload-id <id> [--release-id <id> \| --previous <n>]` | Rolls back to a specific release, or to the n-th previous release (`--previous` defaults to `1`). |
| `norix sandbox list --project <id>` | Lists the sandboxes of a project. |
| `norix sandbox create --project <id> --name <name>` | Creates a long-lived sandbox (TTL and quotas apply). |
| `norix sandbox exec --id <id> -- <command…>` | Runs a command inside an existing sandbox. |
| `norix sandbox destroy --id <id>` | Destroys a sandbox. |
| `norix sandbox run --project <id> -- <command…>` | Creates a sandbox, runs the command, destroys it, and exits with the remote exit code. See [Sandboxes](./sandboxes.md). |
| `norix doctor [--ports 80,443,8080] [--domain <host>] [--disk-path /]` | Read-only check of this host's prerequisites; needs no token or control plane. |
| `norix completions <shell>` | Prints shell completions. |

Shell completions:

```bash
norix completions bash > /etc/bash_completion.d/norix
```

## Security notes

- Tokens in `~/.norix/token` use mode `0600`.
- `norix env` reveals secrets and is audited (owner/admin).
- Prefer HTTPS in production; loopback HTTP is fine for local labs.
