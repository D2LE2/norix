# Norix — Vision & Roadmap

> The self-hosted PaaS with a real scheduler and hard multi-tenant isolation.
> Not "Docker on one server with a nice UI" — a control plane that places, isolates and reconciles workloads across many nodes.

Status: **1.0.0-rc.1** · Maturity table checked against the code: 2026-12-31 ([#354](https://github.com/D2LE2/norix/issues/354)) · License: Apache-2.0
Living docs: this file (vision) · [`ISSUES.md`](ISSUES.md) (how to find work in GitHub Issues) · [`docs/ESTADO_Y_PLAN_V1.md`](docs/ESTADO_Y_PLAN_V1.md) (sprint detail)

---

## 1. What Norix is

Point Norix at a Git repo or a container image. It builds, schedules replicas across your nodes, reconciles desired vs. observed state, routes traffic through a Caddy edge and terminates TLS. You drive it from a web dashboard, a CLI or a Connect/protobuf API.

| Piece | Tech | Role |
|---|---|---|
| Control plane | Go (Connect RPC), Postgres 16 | API, scheduler, auth, migrations, embedded dashboard |
| Node agent | Rust (tokio) | Enroll, heartbeat, build, run workloads, edge/mesh apply |
| Dashboard | React 19 + Vite | Projects, workloads, nodes, domains, ops |
| Edge | Caddy | Routing + ACME |
| Contracts | protobuf (`proto/v1`) | One API shared by Go, TypeScript and Rust |

### Why it exists

Norix started from two needs of its author. The first was a control plane that runs on any VPS, with its database, in less than 500 MB of memory, so that the server is left for the applications. The second was a safe place to run the code that AI agents write. The agent is in Rust for the same reason: it is always running on every server, so it has to be small.

The first need is met and [measured](docs/user/footprint.md). The second is in beta: a [sandbox](docs/user/sandboxes.md) runs in a micro-VM or in gVisor, with a kernel of its own, on the nodes that have them.

## 2. Why Norix is different

Most self-hosted PaaS tools are Compose-centric: one server (or SSH to several), containers sharing a kernel, a UI on top. Norix is built around different bets:

1. **A real scheduler, not just "deploy to server X".** Spread / binpack, zones, affinity / anti-affinity, `require-KVM`, cordon / drain and orphan reclaim — in the control plane, with tests.
2. **Multi-tenancy as a database property.** Postgres Row-Level Security (`FORCE`, 84 tables, cross-tenant isolation test in CI; requests run as a role that cannot skip it), plus RBAC, OIDC and TOTP. Tenancy is enforced below the application code.
3. **Isolation beyond containers (beta).** [Sandboxes](docs/user/sandboxes.md) run in a micro-VM of Cloud Hypervisor or in gVisor, so the code of a person or of an AI agent does not share the kernel of the node. They start in less than half a second in CI, pause, fork and start from a template. For apps, micro-VMs and Wasmtime are experimental.
4. **Tiny footprint.** Rust agent (9 MiB binary, 9 MiB of memory) and a single Go control-plane binary (38 MiB, UI embedded). With 10 apps, Norix and its PostgreSQL use 124 MiB of memory ([measured](docs/user/footprint.md)). No Swarm, no Kubernetes.
5. **One typed API for everything.** The dashboard, agent, CLI and SDKs speak the same protobuf contracts, so integrations and automation are first-class, not an afterthought.
6. **Built-in HA and mesh primitives.** Control-plane leases, WireGuard mesh planning, and a Patroni deployment recipe for Postgres.

**Who it's for:** teams and platform builders who need to run many apps (or other people's apps) across several machines they control, with tenants separated by the database and control over where each app runs — internal developer platforms, hosting providers, agencies running client workloads. Running code that you do not trust is in beta, only in [sandboxes in a micro-VM or with gVisor](docs/user/sandboxes.md#isolation).

**Who it's not for (yet):** someone who wants hundreds of ready-made apps on a single VPS. Norix has 25, WordPress among them; Coolify and Dokploy have far more.

## 3. Honest status (feature maturity)

We label every capability so nobody has to guess. Source: review of the code and of the CI jobs of 2026-12-31. "In CI" means that a job runs it on every pull request.

| Maturity | Meaning |
|---|---|
| **Stable** | Implemented, tested, documented |
| **Beta** | Works on the happy path; gaps or limited tests |
| **Experimental** | Behind a flag / partially wired; do not rely on it |
| **Planned** | Not in code yet |

| Capability | Maturity | Notes |
|---|---|---|
| Deploy from image | Stable | Docker or containerd (nerdctl) through the agent; browser and multi-node tests in CI |
| Deploy, stop and delete without leftovers | Stable | A restart of Norix does not touch the containers (#315), a delete ends when the server confirms it (#293), and a server that comes back removes old copies (#501); in CI |
| Scheduler, cordon / drain | Stable | Spread, binpack, zones; three nodes in CI (#312) |
| Upgrade from the previous version | Stable | N-1 → N with data and running apps, in CI (#313) |
| Sign-in protection, first admin, signed releases | Stable | Limits on password guessing (#366), installation token (#368), and `cosign` signatures checked by the installers and by `update` (#378, #540) |
| Multi-tenancy (RLS), RBAC, audit log | Stable | Every request runs as a restricted database role (#365); isolation test in CI |
| Backup and restore of the control plane | Beta | By hand, on the server of the panel and in the place outside, if you chose one (#484). CI restores a backup and checks the data (#349), also after a failure in the middle (#592) and on a new server, with the nodes and apps as before (#480) |
| Deploy from Git (Dockerfile, Containerfile, Railpack) | Beta | Railpack examples in CI; private repositories with a deploy key for each app (#328) |
| Compose stacks | Beta | Run as one unit by the agent. Cannot ask for access to the server (#540) |
| Rolling updates | Beta | The old container answers until the new one is ready (#517). Apps with a volume or a fixed port stop first |
| Releases and rollback | Beta | Immutable releases, one click |
| Domains, proxy and HTTPS | Beta | Docker installs start one Caddy for the panel and the apps, with Let's Encrypt (#518); in CI with a test authority. Other servers need their proxy started by hand. A new domain can wait for a code in its DNS (#829), off by default and tried only with a simulated DNS |
| Accounts of GitHub, GitLab and Gitea | Beta | Repositories from a list, deploy on push and previews (#327). In CI with a real Gitea; GitHub and GitLab only simulated |
| Push webhooks | Beta | Own secret, HMAC, only the branch of the app (#367) |
| Managed databases | Beta | PostgreSQL, MySQL, MariaDB and Redis, private network (#512), checked backup and restore (#511), scheduled backups (#522), and the whole cycle until deletion in CI (#347), also on arm64 (#739). MongoDB is not planned: run it as an application or in a Compose stack |
| Live replica of PostgreSQL | Beta | On another node, encrypted, with a manual change of primary that loses nothing when both answer. In CI with two separate servers, and one of them killed (#738, [ADR-013](docs/adr/ADR-013-postgres-replica.md)). In the panel, the CLI and the API. Not tried on servers of different providers |
| Scheduled jobs | Beta | From the panel, the API and the CLI, with history and retries (#482). In CI, the control plane in charge dies at the time of a run, and each time runs once |
| Persistent volumes | Beta | Named volumes; the app stays on its server (#16). Backups outside or on the node, automatic ones and restore, from the panel and the terminal; in CI, a lost server and another one with its data (#484) |
| Variables (organization, team, project, environment, app) | Beta | Secrets encrypted with AES-GCM (#353) |
| OIDC, SAML, TOTP | Beta | The whole sign-in is tested in CI with a simulated provider: wrong key, repeated answer (#344). Not tested in CI with a real one |
| Teams, invitations, quotas, usage | Stable | The limits are tested through the API with a real database (#344) |
| Preview environments | Beta | GitHub pull requests. From the webhook to the address and back, tested with a simulated GitHub and node (#350). Not for pull requests of forks |
| Dashboard | Beta | English and Spanish; create → deploy → delete in a real browser in CI (#314) |
| CLI | Beta | Deploy, logs, variables, domains, nodes, rollback, update (#351) |
| Personal access tokens | Stable | For the CLI, MCP and Terraform. A token can only look, or do the same as its user (#352). Shown once, revoked and expired in CI (#344) |
| MCP server for AI clients | Beta | In the panel, at `/mcp`: apps by name, status, what they use now, logs, deploy, rollback, scale (#352, #603). Its page has questions ready to copy (#822) |
| Terraform provider | Beta | Creates, imports, changes and destroys projects, apps with their variables, domains, databases, shared variables and nodes, in CI (#335, #336, #337). Not in the Registry yet |
| App catalog | Beta | 25 services, each with a fixed version; Norix creates the database of the ones that need it (#329). All of them start every night in CI, and the ones that change in each pull request |
| Notifications | Beta | Webhook, Slack, Discord, Telegram, email |
| Workload identity (OIDC) | Beta | A signed token for each app and sandbox, checked in CI by a real Vault (#491). In the panel, the CLI and the API. Not tried yet with a real account of AWS or Google Cloud |
| Audit export | Beta | Signed webhook, syslog with TLS and S3, at least once and in order, in CI (#485). The panel shows the log and the destinations. Not tried with a paid SIEM |
| External secrets | Beta | Vault and OpenBao with AppRole, and AWS Secrets Manager with an access key. In CI with a real Vault and a server that works like AWS (#483). In the panel, the CLI and the API. Not tried with a real account of AWS |
| Use of the nodes, apps and databases | Beta | Processor and memory in the page of each app and database (#820), with a memory limit for a database that changes without stopping it (#832), and an hour, a day or 7 days in Metrics (#821). In CI the memory is compared with `docker stats`. A Compose app has its total and each service (#833). Nodes without Docker are not measured. Not tried on real servers |
| Map of a project | Beta | Domains, apps and databases, with what depends on what (#823). It only shows |
| Log drains | Beta | JSON lines, syslog with TLS and OTLP, in CI with an OpenTelemetry Collector (#481). Also the output of the sandboxes, if you choose it. In the panel, the CLI and the API. Not tried with a paid service |
| Autoscaler | Beta, off by default | `NORIX_AUTOSCALER=1`; policy per app (#49) |
| WireGuard mesh | Beta | On by default, with rollback and key rotation (#48). CI connects three agents on one machine (#348); real servers are left (#595) |
| High availability | Beta | Leases between control planes; the Patroni failover recipe is tested in CI (#52) |
| Sandboxes | Beta | On the nodes, in a micro-VM, in gVisor or in a container, with hostile code in CI in the three. **A container is not safe for code you do not trust** ([sandboxes](docs/user/sandboxes.md)). With copies, templates, volumes, pause, fork, rules and usage in the panel, the API, the CLI and the SDKs. Micro-VMs were tried in CI and not on real servers. No external review yet. The design: [ADR-009](docs/adr/ADR-009-sandboxes-scope-and-releases.md), [ADR-010](docs/adr/ADR-010-sandbox-isolation-tiers.md), [ADR-011](docs/adr/ADR-011-sandbox-control-plane-guest-snapshots.md) |
| Wasm (Wasmtime) | Experimental | A process that stops starts again, tested in CI with a real Wasmtime (#341). A function can reach the network of its server |
| Apps in a micro-VM (Cloud Hypervisor, Firecracker) | Experimental | The guest runs the program of the image (#342), without the variables of the app and with a network that you connect by hand |
| SDK of E2B with Norix | Experimental, off by default | [A part of its protocol](docs/user/e2b-compat.md), with `NORIX_E2B=1`. In CI with the published packages |
| Models for the sandboxes | Beta | The sandboxes use a model without having its key, with the tokens counted and budgets in tokens or dollars (#486). In the panel, the CLI and the API. In CI with a provider of test, not with a real one |
| Ask a person before | Beta | A sandbox waits for a yes before it reaches a new site, uses a key or runs a command of the API (#490). In the CLI and the API; its page comes later |
| Traces of a sandbox | Beta | What a sandbox did goes as OpenTelemetry traces to a destination of yours: commands, models with their tokens, places and approvals (#489). In the panel, the CLI and the API |
| Recordings of a sandbox | Beta, off by default | What its commands and its terminals showed, without the secrets that Norix knows (#489). In the CLI and the API; its page comes later |
| Code that keeps its variables | Beta | Python and JavaScript in a sandbox, with tables and charts in the answer (#438). In the CLI, the API, the SDKs and MCP; its page comes later |
| Code of a repository in a sandbox | Beta | It starts with the code, and Norix opens a pull request with the changes; no key enters there (#492). Tried with a simulated Gitea, and not with a real account. In the CLI, the API, the SDKs and MCP; its page comes later |
| Checkpoints of a sandbox | Beta | It goes back to where it was, in its place, and others start from there (#487). In the CLI, the API, the SDKs and MCP; its page comes later |
| Sandboxes that work together | Beta | The ones of a session have a private network in one node, and end together (#488). In the CLI, the API, the SDKs and MCP; its page comes later |
| The same work many times | Beta | A batch runs a command for each item, with a sandbox of its own, and leaves room in the nodes for the rest (#494). In the CLI, the API, the SDKs and MCP; its page comes later |
| Sandboxes that start alone | Beta | With a signed webhook, a time or a message of NATS JetStream, and a signed result (#495). In CI with a real NATS, and not with an account of GitHub. In the CLI and the API; its page comes later |
| A browser and a desktop in a sandbox | Beta | Chromium for Playwright and for assistants, and a desktop that is used with the mouse and the keyboard (#439, #440). In CI with the real programs in the three isolations. In the CLI, the API, the SDKs and MCP; their page comes later |
| MCP servers in a sandbox | Beta | Tools of other people, apart from your data and with an address with a token (#493). In the CLI and the API; its page comes later |
| Sandboxes for agents of other frameworks | Beta | Claude Agent SDK, OpenAI Agents SDK and LangGraph, in the SDK for Python (#442, #496). In CI with a real sandbox and a model of test, not with a real one. The package is not in PyPI yet |
| SDKs (TypeScript, Python, Go) | Experimental | Small clients in `sdk/`: health in the three, and everything of the sandboxes |
| Apps that stop without visits | Beta, off by default | They wake up with the next visit, in any language ([guide](docs/user/idle-apps.md)). In CI with the real panel, agent and Caddy (#359, #725), with [their times and memory](docs/user/footprint.md#apps-that-sleep-without-visits). Not tried on real servers. [ADR-008](docs/adr/ADR-008-idle-apps.md) |

**Known limits of rc.1:** Norix does not download again a tag that changed, such as `latest`, and ignores the thresholds of the health checks ([#373](https://github.com/D2LE2/norix/issues/373)): deploy with a new tag or a digest.

## 4. How we compare (Nov 2026)

Competitor data comes from their public docs and third-party reviews (Coolify's own comparison page, Dokploy docs, independent reviews) checked in Nov 2026; verify before quoting. ✅ yes · ◐ partial · ❌ no · — not documented.

| | **Norix** (today) | Coolify | Dokploy | CapRover | Dokku | Kamal |
|---|---|---|---|---|---|---|
| Deploy from Git / image | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ (image) |
| Build without a Dockerfile | ✅ Railpack | ✅ Nixpacks / Railpack | ✅ Nixpacks, Railpack, buildpacks | ◐ | ✅ buildpacks | ❌ |
| Rollbacks | ✅ | ✅ | ✅ | ✅ | ◐ | ✅ |
| Preview deployments | ◐ beta | ✅ | ✅ | — | ◐ | — |
| One-click catalog | ◐ 25 services | ✅ 360+ | ✅ | ✅ | ❌ | ❌ |
| Multi-node | ✅ agents | ◐ SSH, no scheduling | ✅ Swarm + remote servers | ✅ Swarm | ❌ | ◐ SSH hosts |
| Placement control (spread / binpack / zones / affinity) | ✅ | ❌ | ◐ via Swarm | ◐ via Swarm | ❌ | ❌ |
| Cordon / drain | ✅ | ❌ | ◐ via Swarm | ◐ via Swarm | ❌ | ❌ |
| DB-enforced multi-tenancy (RLS) | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ |
| RBAC / SSO | ✅ RBAC, OIDC, SAML (#55), TOTP | ◐ team-wide roles | ◐ custom roles are Enterprise | ◐ 2FA in Pro | ❌ | ❌ |
| Isolation beyond containers | ◐ sandboxes in a micro-VM or gVisor (beta) | ❌ | ❌ | ❌ | ❌ | ❌ |
| MCP server for AI agents | ✅ (#53) | ✅ | — | — | — | — |
| Terraform provider | ✅ (#57) | ◐ | — | — | — | — |
| Team quotas & usage metering | ✅ (#56) | ✅ | — | — | — | — |
| Typed API shared with the agent | ✅ protobuf | REST | REST | REST | CLI | CLI |
| Persistent volumes / backups UX | ◐ app volumes + DB backups | ✅ | ✅ | ◐ | ✅ plugins | ◐ accessories |
| Community / maturity | New (beta) | Very large (60K+ stars) | Large | Medium | Very large | Large |

**Creating something** follows the same idea as Coolify (choose, configure, deploy) with fewer questions and a small catalog that CI checks: [New resource: Norix and Coolify](docs/user/new-resource-vs-coolify.md).

**Takeaway.** Norix will not win by matching Coolify's catalog first. It wins where others are structurally weak: placement, tenancy and isolation. The basics (rollbacks, volumes, builds without a Dockerfile, HTTPS) are there in beta, and CI now checks the paths that used to leave leftovers behind.

## 5. Roadmap

Stages are ordered by dependency and impact. Each stage has an **exit criterion** — a statement we can check, not a date. Issue numbers are **GitHub issues** (see [`ISSUES.md`](ISSUES.md)).

### Stage 0 — Trust & safety (done for rc.1)
*Goal: nobody is surprised by what Norix does, and the obvious attack paths are closed.*
- Webhook HMAC ([#3](https://github.com/D2LE2/norix/issues/3)), SSRF-safe Git clone ([#4](https://github.com/D2LE2/norix/issues/4)), installer/binary integrity ([#5](https://github.com/D2LE2/norix/issues/5) — SHA256 + cosign when bundle present), TLS-first admin bootstrap ([#6](https://github.com/D2LE2/norix/issues/6) — loopback/HTTPS or opt-in), fail-closed secrets ([#7](https://github.com/D2LE2/norix/issues/7)), encrypted env vars ([#8](https://github.com/D2LE2/norix/issues/8) — AES-GCM + API mask), safe CORS ([#9](https://github.com/D2LE2/norix/issues/9)), Docker-socket threat model ([#10](https://github.com/D2LE2/norix/issues/10)).
- Vulnerability scanning in CI ([#12](https://github.com/D2LE2/norix/issues/12)).
- Truthful docs: maturity table ([#354](https://github.com/D2LE2/norix/issues/354)).
- Checklist with the evidence of each control: [`STAGE0_RC1_CHECKLIST.md`](docs/runbooks/STAGE0_RC1_CHECKLIST.md) ([#319](https://github.com/D2LE2/norix/issues/319)).
- **Exit:** our own review finds no Critical/High open; every feature in the README matches its maturity label. *No external review has been done: that is still open.*

### Stage 1 — Table stakes (→ 1.0.0-rc.1)
*Goal: a developer can take a normal app from repo to HTTPS in production and recover from a bad deploy.*
- Release history + rollback ([#14](https://github.com/D2LE2/norix/issues/14)), rolling updates ([#15](https://github.com/D2LE2/norix/issues/15)), volumes ([#16](https://github.com/D2LE2/norix/issues/16)), probes ([#17](https://github.com/D2LE2/norix/issues/17)).
- Build without Dockerfile ([#18](https://github.com/D2LE2/norix/issues/18)), real managed DBs ([#20](https://github.com/D2LE2/norix/issues/20)), env/secret UX ([#23](https://github.com/D2LE2/norix/issues/23)).
- HTTPS out of the box ([#26](https://github.com/D2LE2/norix/issues/26)), user API tokens ([#22](https://github.com/D2LE2/norix/issues/22)).
- Real CLI ([#28](https://github.com/D2LE2/norix/issues/28)). Typed SDKs moved out of this repo ([#29](https://github.com/D2LE2/norix/issues/29)).
- **Exit:** the 10-minute walkthrough (install → deploy → domain → HTTPS → rollback) works on a fresh VPS with no manual Caddy / ACME assembly.

### Stage 2 — Production confidence (→ 1.0.0)
*Goal: we can prove it works across nodes and across upgrades.*
- Multi-node E2E ([#37](https://github.com/D2LE2/norix/issues/37)), upgrade N-1 → N ([#38](https://github.com/D2LE2/norix/issues/38)), agent coverage ([#39](https://github.com/D2LE2/norix/issues/39)), load/chaos ([#40](https://github.com/D2LE2/norix/issues/40), [#41](https://github.com/D2LE2/norix/issues/41)), Playwright ([#42](https://github.com/D2LE2/norix/issues/42)).
- Footprint / scale limits ([#43](https://github.com/D2LE2/norix/issues/43), [#45](https://github.com/D2LE2/norix/issues/45)), faster reconcile ([#44](https://github.com/D2LE2/norix/issues/44)).
- Since 2026-12-30, 1.0.0 also has what was planned for 1.1.0 and 1.2.0: sandboxes with gVisor (beta), log drains, external secrets, audit export, workload identity, a live replica of PostgreSQL, MariaDB and the Terraform provider.
- **Exit:** CI runs a 3-node scenario (deploy, drain, kill agent, upgrade) green; published numbers for memory, nodes and workloads supported.

### Stage 3 — Differentiation (1.x)
*Goal: deliver the things nobody else in self-hosted PaaS has.*
- Micro-VM GA ([#46](https://github.com/D2LE2/norix/issues/46)), Wasm GA ([#47](https://github.com/D2LE2/norix/issues/47)), WireGuard default ([#48](https://github.com/D2LE2/norix/issues/48)), autoscaler GA ([#49](https://github.com/D2LE2/norix/issues/49)).
- Sandboxes API ([#50](https://github.com/D2LE2/norix/issues/50)), Firecracker ([#51](https://github.com/D2LE2/norix/issues/51)), Postgres HA runbook ([#52](https://github.com/D2LE2/norix/issues/52)).
- **Exit:** a multi-tenant demo where two tenants' workloads run in separate micro-VMs on shared nodes, with a documented isolation model.

### Stage 4 — Ecosystem (1.x → 2.0)
- MCP server ([#53](https://github.com/D2LE2/norix/issues/53)), quotas ([#56](https://github.com/D2LE2/norix/issues/56)), app catalog ([#54](https://github.com/D2LE2/norix/issues/54)), SAML ([#55](https://github.com/D2LE2/norix/issues/55)), Terraform ([#57](https://github.com/D2LE2/norix/issues/57)).
- **Exit:** third parties ship templates and integrations without touching core.

## 6. Principles

1. **Label maturity honestly.** A flag-gated feature is "Experimental", never "ready".
2. **Secure by default.** Safe defaults beat convenient ones; convenience goes in an explicit opt-in.
3. **State is reconciled, not scripted.** Desired vs. observed, idempotent, safe to retry.
4. **One contract.** Anything the dashboard can do, the API, CLI and SDKs can do.
5. **Small and boring to operate.** Few moving parts; a single binary plus an agent.

## 7. Non-goals

- Replacing Kubernetes for large, heterogeneous clusters.
- A hosted SaaS offering inside this repository.
- Supporting every language runtime natively — we build images (Dockerfile, Railpack) and run them.

## 8. Contributing

- Pick an issue from `ISSUES.md` (labels: `good first issue`, `help wanted`, area labels such as `area/agent`, `area/control-plane`, `area/web`, `area/security`).
- Read `CONTRIBUTING.md` / `CONTRIBUTING.es.md`: branch from **`main`**, PR to **`main`**.
- Security problems: report privately per `SECURITY.md`.

*We keep this file short on purpose. If a claim here is wrong, open an issue — correcting it is a contribution.*
