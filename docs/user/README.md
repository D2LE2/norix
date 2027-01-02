# Norix user guide

Official documentation for **people who run apps on Norix** — after the panel is installed.

| | |
|---|---|
| **Install the platform** (operators) | [`README.md`](../../README.md) · [`runbooks/BARE_INSTALL.md`](../runbooks/BARE_INSTALL.md) |
| **Use the dashboard** (this guide) | Start → [Getting started](./getting-started.md) |
| **Español** | [`es/README.md`](./es/README.md) |
| **Upgrade / uninstall** | [`UPDATE_AND_UNINSTALL.md`](../UPDATE_AND_UNINSTALL.md) |
| **Postgres HA (Patroni)** | [`runbooks/POSTGRES_HA_FAILOVER.md`](../runbooks/POSTGRES_HA_FAILOVER.md) · [ES](../runbooks/POSTGRES_HA_FAILOVER.es.md) (#52) |
| **Contribute code** | [`CONTRIBUTING.md`](../../CONTRIBUTING.md) |

## Contents

0. [From an empty server to your first app](./walkthrough.md) — install, deploy, HTTPS, go back, delete
1. [Getting started](./getting-started.md) — first login, org, project
2. [Dashboard overview](./dashboard.md) — navigation map
3. [Projects & apps](./projects-workloads.md)
3b. [Environments & shared variables](./environments-variables.md) — merge order, secrets, usage
3c. [Variable stores](./variable-stores.md) — scoped stores overview
3d. [Secrets from Vault or AWS](./external-secrets.md) — a variable says where the secret is (Beta)
3e. [Enter a cloud without saved keys](./workload-identity.md) — a token for each app, for AWS, Google Cloud or Vault (Beta)
3f. [Models for the sandboxes](./sandbox-models.md) — without their key, with budgets (Beta)
3g. [Ask a person before](./sandbox-approvals.md) — what a sandbox only does after a yes (Beta)
3h. [The traces of an assistant](./agent-tracing.md) — what it did in its sandbox, in your OpenTelemetry (Beta)
3i. [Recordings of a sandbox](./sandbox-recordings.md) — see again what its commands showed (Beta)
3j. [Code from a repository](./sandbox-git.md) — a sandbox that starts with it, and a pull request with what changed (Beta)
3k. [The same work many times](./sandbox-batches.md) — a sandbox for each item, and its results (Beta)
3l. [Sandboxes that start alone](./sandbox-triggers.md) — with a signed webhook, a time or a queue (Beta)
3m. [A browser and a desktop](./sandbox-browser.md) — for Playwright and for assistants, in a sandbox (Beta)
3n. [MCP servers in a sandbox](./hosted-mcp-servers.md) — tools of other people, apart from your data (Beta)
3o. [Sandboxes in your agents](./agent-frameworks.md) — Claude Agent SDK, OpenAI Agents SDK and LangGraph (Beta)
3d. [App templates](./app-templates.md) — one-click catalog (#54)
3e. [New resource: Norix and Coolify](./new-resource-vs-coolify.md) — what is alike, what is different and what is missing
4. [Deploying](./deploying.md) — image, Git, Compose
4f. [Private Git repositories](./deploy-keys.md) — a deploy key for each app (#328)
4g. [Repositories of GitHub, GitLab and Gitea](./git-providers.md) — a connected account (#327)
4a. [Compose stacks](./compose-stacks.md) — whole compose file as one unit via `docker compose`
4b. [Release history & going back to a version](./releases-rollback.md) — immutable snapshots, one-click restore
4c. [Rolling updates](./rolling-updates.md) — start-before-stop, maxSurge / maxUnavailable
4d. [Probes](./probes.md) — liveness / readiness HTTP·TCP·exec
4g. [Scheduled jobs](./cron-jobs.md) — run a command at a time, with history and retries
4h. [Apps that stop without visits](./idle-apps.md) — and wake up with the next one
4e. [Persistent volumes](./volumes.md) — named Docker mounts, sticky node, backup/delete
5. [Nodes & agents](./nodes-agents.md) — workers, key to add a node, updates
5a. [Faster reconcile](./faster-reconcile.md) — WatchDesired long-poll vs check-in (#44)
5b. [Docker socket](./docker-socket.md) — who mounts `docker.sock`, proxy/rootless
5b2. [Hosted mode](./hosted-mode.md) — the panel runs nothing on its own server (#677)
5c. [Agent authentication](./agent-auth.md) — rotate/revoke node token, optional mTLS
5d. [CLI (`norix`)](./cli.md) — Rust CLI: deploy, logs, nodes, going back to a version
5e. [AI assistants](./mcp.md) — connect Claude Code or another MCP client from the panel (#603)
5f. [Terraform provider](./terraform.md) — projects, apps, domains, nodes (#57)
5g. [Web shell](./web-shell.md) — interactive terminals on node hosts and apps (owner/admin)
6. [Domains & TLS](./domains.md)
7. [Production TLS](./production-tls.md) — domain → DNS → certs → HTTPS panel + apps
8. [Databases](./databases.md)
9. [Network & edge](./network.md)
9b. [Preview environments](./previews.md) — PR → unique URL (#21)
10. [Ops & backups](./ops.md)
10a. [Logs and metrics outside of Norix](./log-drains.md) — Loki, Datadog, syslog, OpenTelemetry (Beta)
10b. [Send the audit log to another system](./audit-export.md) — a SIEM or a bucket (Beta)
10b. [Scale limits](./scale-limits.md) — configurable hard caps (#45)
10b2. [Autoscaler](./autoscaler.md) — HPA CPU/mem/RPS + UI (#49)
10b3. [Wasm runtime](./wasm.md) — OCI → Wasmtime + edge (Experimental)
10c. [Resource footprint](./footprint.md) — binary size / RSS (#43)
10d. [Chaos tests](./chaos.md) — agent crash, CP/DB restart, partition (#41)
10e. [Sandboxes](./sandboxes.md) — run code apart from the rest, for a while (Beta), also [an assistant that writes code](./sandbox-agent-demo.md) and [with the SDK of E2B](./e2b-compat.md) (Experimental)
10f. [Micro-VM isolation](./microvm-isolation.md) — Cloud Hypervisor runtime (Experimental)
11. [Access & teams](./access.md)
12. [Troubleshooting](./troubleshooting.md)
13. [Load tests (k6)](./load-tests.md) — smoke + full API scenarios

## What Norix is

Norix is a **self-hosted PaaS panel**. You (or your admin) install it on your own VPS. From the web UI you:

- create **projects** and **apps** (apps)
- deploy from a **container image** or **Git repo**
- attach **domains** with TLS
- run **agents** on one or more machines that execute containers
- manage **databases**, **sandboxes**, **previews**, and **ops** (backups / alerts)

What is stable and what is not: [maturity table](../../VISION.md#3-honest-status-feature-maturity). Your version is under the logo of the panel, and in `GET /status`.
