# v1.0.0 release gate

🇪🇸 [Español](./V1_0_0_RELEASE_GATE.es.md)

What has to be true before the `v1.0.0` tag exists (#470). A row is `ready` only with a link that anyone can open. The tag needs every row `ready`, or a written reason to leave it for later.

**Last review:** 2027-01-02, on `main` at `e4db90c`. "CI" is [its run on that commit](https://github.com/D2LE2/norix/actions/runs/53262062817): every job passed. Since 2026-12-30 this version also has what was planned for 1.1.0 and 1.2.0, so this page replaces the gates of [#740](https://github.com/D2LE2/norix/issues/740) and [#741](https://github.com/D2LE2/norix/issues/741).

## Trust and safety (Stage 0)

| Criterion | Evidence | State |
|---|---|---|
| No open issue with the label `stage/0` | [Search](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0): 0 | ready |
| Vulnerability scan without high or critical results | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Security vulnerability scans* | ready |
| Security review of everything that changed since rc.1 | [#678](https://github.com/D2LE2/norix/issues/678) until 2026-12-29, [#771](https://github.com/D2LE2/norix/issues/771), [#795](https://github.com/D2LE2/norix/issues/795) and [#794](https://github.com/D2LE2/norix/issues/794) for everything that came after it: sandboxes, integrations, replica, services, Terraform and their screens. What was found is fixed, with its tests. Nothing critical or high is open | ready |
| The [security checklist](./STAGE0_RC1_CHECKLIST.md) passes on the commit of the tag | Last run: 2027-01-02, on `e4db90c`, all `pass`. Repeat it if the code changes before the tag | ready |
| Each feature has an honest label | [Maturity table](../../VISION.md#3-honest-status-feature-maturity), [#354](https://github.com/D2LE2/norix/issues/354) | ready |

Nobody outside the project has reviewed the security. The README says so.

## It works on several servers and after an update (Stage 2)

| Criterion | Evidence | State |
|---|---|---|
| Three nodes in CI: deploy, empty one, kill the agent of another | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Multi-node E2E*, [`test/multinode/smoke.sh`](../../test/multinode/smoke.sh), [#312](https://github.com/D2LE2/norix/issues/312) | ready |
| Update from the last published version | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Upgrade smoke*, [`ci-upgrade-smoke.sh`](../../scripts/ci-upgrade-smoke.sh), [#313](https://github.com/D2LE2/norix/issues/313). It finds the last release by itself. It updates one panel, not the three nodes: that is in [#595](https://github.com/D2LE2/norix/issues/595) | ready |
| Published numbers of memory and limits | [Footprint](../user/footprint.md) and [scale limits](../user/scale-limits.md) | ready |
| Load: 32 nodes and 100 apps for an hour | [Measured again](https://github.com/D2LE2/norix/actions/runs/53249107933) on 2027-01-02, with everything of this version: 0 errors, 70 MiB the panel and 286 MiB PostgreSQL at most, and the memory of the panel does not grow. The nodes are simulated. [The figures before](../user/footprint.md#100-apps-and-32-nodes) | ready |
| Failures on purpose and all the services | [nightly run of `e4db90c`](https://github.com/D2LE2/norix/actions/runs/53262100163): the four jobs passed, with the 25 services | ready |
| The same tests on real servers | [#595](https://github.com/D2LE2/norix/issues/595) | **pending** |
| The [walkthrough](../user/walkthrough.md) from an empty server | Last time with rc.1 ([#318](https://github.com/D2LE2/norix/issues/318)). Repeat it with this version | **pending** |

## The product

| Criterion | Evidence | State |
|---|---|---|
| New panel | [#602](https://github.com/D2LE2/norix/issues/602) | ready |
| One flow to create anything | [#321](https://github.com/D2LE2/norix/issues/321) | ready |
| Core features | [#343](https://github.com/D2LE2/norix/issues/343) | ready |
| The more careful style of the whole panel | [#733](https://github.com/D2LE2/norix/issues/733), and [#764](https://github.com/D2LE2/norix/issues/764) for the phone. CI compares every page with its image | ready |
| The disk of the nodes: warning and cleanup | [#732](https://github.com/D2LE2/norix/issues/732). The automatic cleanup is off until someone turns it on | ready |
| Accounts of GitHub, GitLab and Gitea | [#327](https://github.com/D2LE2/norix/issues/327): the code is in `main`. CI uses a real Gitea, and simulated GitHub and GitLab. Not tried with real accounts | **pending** |
| Apps that stop without visits | Its own table: [below](#apps-that-stop-without-visits-742) | ready |

## Apps that stop without visits ([#742](https://github.com/D2LE2/norix/issues/742))

| Criterion | Evidence | State |
|---|---|---|
| An app without visits stops and gives its memory back | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Logs, secrets, audit…*, [`idle-apps.sh`](../../test/smoke/idle-apps.sh). [Measured](../user/footprint.md#apps-that-sleep-without-visits) ([#725](https://github.com/D2LE2/norix/issues/725), [#362](https://github.com/D2LE2/norix/issues/362)) | ready |
| The first visit wakes it and gets its answer | The same test. p50 and p95 in the same table ([#359](https://github.com/D2LE2/norix/issues/359)) | ready |
| 100 visits at once start it once, and none is lost | The same test, by the domain | ready |
| Off by default, and an open connection keeps the app on | The same test, and `TestIdleApps` with PostgreSQL ([#357](https://github.com/D2LE2/norix/issues/357)). Norix cannot know that an app works when nobody enters: the panel and the guide warn | ready |
| If it does not wake up, the visitor gets a clear error and the owner a notice | The same test | ready |
| The panel tells "asleep" from "failed" | [`idle.spec.ts`](../../web/e2e/idle.spec.ts) ([#360](https://github.com/D2LE2/norix/issues/360)) | ready |
| An own security review | [What it found](https://github.com/D2LE2/norix/issues/742), corrected before it reached `main` | ready |
| On real servers | [#595](https://github.com/D2LE2/norix/issues/595) | **pending** |

## What each app uses, the assistants, the map and the domains

| Criterion | Evidence | State |
|---|---|---|
| The panel shows the processor and the memory of each app and database, and says when there is no data | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`idle-apps.sh`](../../test/smoke/idle-apps.sh) and [`managed-databases.sh`](../../test/smoke/managed-databases.sh), with real containers ([#820](https://github.com/D2LE2/norix/issues/820)) | ready |
| Metrics of 1 hour, 1 day and 7 days, and the summary can run twice | `TestSevenDaysInQuarters` with PostgreSQL, [`metrics-period.spec.ts`](../../web/e2e/metrics-period.spec.ts) ([#821](https://github.com/D2LE2/norix/issues/821)) | ready |
| Requests to copy for an AI assistant, and the tools that answer them | [`assistant-requests.spec.ts`](../../web/e2e/assistant-requests.spec.ts) ([#822](https://github.com/D2LE2/norix/issues/822)) | ready |
| Each request, with a real assistant | [#822](https://github.com/D2LE2/norix/issues/822), together with [#441](https://github.com/D2LE2/norix/issues/441) | **pending** |
| The map of a project says what depends on what, without the value of any variable | `TestProjectConnections` with PostgreSQL, [`project-map.spec.ts`](../../web/e2e/project-map.spec.ts) ([#823](https://github.com/D2LE2/norix/issues/823)) | ready |
| A memory limit for a database, without stopping it | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`managed-databases.sh`](../../test/smoke/managed-databases.sh) with the four engines, and [`postgres-replica.sh`](../../test/smoke/postgres-replica.sh) for its replica ([#832](https://github.com/D2LE2/norix/issues/832)) | ready |
| What a Compose app uses, and its limits are real | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`git-providers.sh`](../../test/smoke/git-providers.sh), with real containers ([#833](https://github.com/D2LE2/norix/issues/833)) | ready |
| An app does not take the name of a port of a sandbox | `TestSandboxReview` with PostgreSQL ([#828](https://github.com/D2LE2/norix/issues/828)) | ready |
| A new domain can wait for a code in its DNS. Off by default | `TestANewDomainProvesWhoseItIs`, with a simulated DNS ([#829](https://github.com/D2LE2/norix/issues/829)) | ready |
| The same, with a public DNS | [#595](https://github.com/D2LE2/norix/issues/595) | **pending** |
| An own security review of all of this | [What it found](https://github.com/D2LE2/norix/issues/820#issuecomment-8300572627), corrected before it reached a version | ready |

## Sandboxes ([#740](https://github.com/D2LE2/norix/issues/740))

| Criterion | Evidence | State |
|---|---|---|
| A command runs on a node, in gVisor, from the panel, the API, the CLI, both SDKs and MCP | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Sandboxes in containers and gVisor*, [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh) | ready |
| Never less isolation than was asked | `TestChooseSandboxNode`, `TestLiveSandboxIsolationIsNeverLower` | ready |
| Without permission: no internet, panel, nodes or other sandboxes | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet`, `TestLiveSandboxesDoNotSeeEachOther` | ready |
| Hostile code, in CI, in a container, gVisor and a micro-VM | `TestLiveHostile…`, [threat model](../threat-model-sandboxes.md) | ready |
| Micro-VMs, copies, pause, templates, volumes, rules and several panels | [Release gate of the sandboxes](./SANDBOX_RELEASE_GATE.md), with what shows each thing. Only on the machines of CI | ready |
| Micro-VMs on a real server with KVM | [#595](https://github.com/D2LE2/norix/issues/595) | **pending** |
| The screens of what is new: pause, copies, templates, volumes, activity, usage, rules and choosing a micro-VM | [#451](https://github.com/D2LE2/norix/issues/451) and [#342](https://github.com/D2LE2/norix/issues/342), approved and in `main` with [#801](https://github.com/D2LE2/norix/pull/801). The browser tests use a real panel, and a real node for the sandbox. The rules of one project and the keys that the node puts stay in the CLI, by decision | ready |
| A security review by people from outside | [#476](https://github.com/D2LE2/norix/issues/476): the brief is ready | **pending** |
| They end and leave nothing, also if the agent starts again | [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh) | ready |
| The guides say what is not protected, and that it is **beta** | [Sandboxes](../user/sandboxes.md#what-it-does-not-protect) | ready |
| The terminal, the files, the network and the ports in the panel | [#415](https://github.com/D2LE2/norix/issues/415), [#786](https://github.com/D2LE2/norix/pull/786). CI creates one on a node, writes in its terminal, uploads a file and deletes it from the browser | ready |
| A coding agent works in a sandbox | The screen is there. Not tried with the key of a real model: [#647](https://github.com/D2LE2/norix/issues/647) | **pending** |

## Teams, integrations and databases ([#741](https://github.com/D2LE2/norix/issues/741))

| Criterion | Evidence | State |
|---|---|---|
| A secret of Vault and one of AWS reach an app, and are not in logs, audit or API | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/external-secrets.sh`](../../test/smoke/external-secrets.sh). AWS is simulated ([#483](https://github.com/D2LE2/norix/issues/483)) | ready |
| Logs, metrics and audit arrive outside. With the destination down, the apps go on and Norix says what was lost | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/log-drains.sh`](../../test/smoke/log-drains.sh) and [`test/smoke/audit-export.sh`](../../test/smoke/audit-export.sh) ([#481](https://github.com/D2LE2/norix/issues/481), [#485](https://github.com/D2LE2/norix/issues/485)) | ready |
| The same, with real outside services: one of logs and metrics, and one of audit | [#481](https://github.com/D2LE2/norix/issues/481) and [#485](https://github.com/D2LE2/norix/issues/485): it needs an account | **pending** |
| An app enters a cloud without a saved key | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/identity.sh`](../../test/smoke/identity.sh), with a real Vault. Not tried with AWS or Google Cloud ([#491](https://github.com/D2LE2/norix/issues/491)) | **pending** |
| Terraform creates, imports, changes and destroys each resource, and a second plan is empty | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Managed databases smoke* ([#333](https://github.com/D2LE2/norix/issues/333)) | ready |
| Each service starts, and writes in its volume | [nightly run of `e4db90c`](https://github.com/D2LE2/norix/actions/runs/53262100163), `TestEveryTemplateStarts` ([#329](https://github.com/D2LE2/norix/issues/329)) | ready |
| Each service comes back from a backup | [Nightly run of `e4db90c`](https://github.com/D2LE2/norix/actions/runs/53262100163), [`catalog-backups.sh`](../../test/smoke/catalog-backups.sh) ([#798](https://github.com/D2LE2/norix/issues/798)): the 24 that keep something. RabbitMQ keeps nothing. Not with volumes of more than 1 GB, nor on arm64 | ready |
| A replica of PostgreSQL: the whole cycle, with the loss of a node | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/postgres-replica.sh`](../../test/smoke/postgres-replica.sh) ([#738](https://github.com/D2LE2/norix/issues/738)) | ready |
| MariaDB: the whole cycle | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/managed-databases.sh`](../../test/smoke/managed-databases.sh) ([#739](https://github.com/D2LE2/norix/issues/739)). On arm64, only in CI: [#595](https://github.com/D2LE2/norix/issues/595) | ready |
| Their pages in the panel | [#782](https://github.com/D2LE2/norix/pull/782), [#783](https://github.com/D2LE2/norix/pull/783), [#784](https://github.com/D2LE2/norix/pull/784) and [#785](https://github.com/D2LE2/norix/pull/785), with their tests in the browser | ready |

**Beta in 1.0.0:** sandboxes, and everything in the second table. **Experimental:** Wasm, apps in a micro-VM (Cloud Hypervisor and Firecracker), the part of E2B and the SDKs. All of them can change without a 2.0.

## Decisions of the maintainer

| Decision | State |
|---|---|
| Required checks in `main` | Yes, on 2026-12-29. **Pending:** the account that administers the repository has to turn them on. GitHub does not enforce any today |
| Webhooks from before rc.1 | Solved in [#678](https://github.com/D2LE2/norix/issues/678): they stop working in 1.0.0. [What to do before you update](../UPGRADE.md#to-100) |
| The names, the limits and the ADRs of what joined on 2026-12-30 | **Pending:** the list is in one comment of [#740](https://github.com/D2LE2/norix/issues/740) |
| Publish 1.0.0 | **Pending** |

The checks to require, in *Settings → Branches* or *Rules*. They are the ones that run in each pull request to `main` since [#769](https://github.com/D2LE2/norix/pull/769). Copy each line as it is: `Managed databases smoke (#511,` has no end because its name in `ci.yml` has a ` #`, which starts a comment.

```text
Alerts of the service objectives (#480)
Browser E2E (#314)
Build Control Plane (Go)
Build Rust Agent
Build Rust CLI
Build Rust MCP server
Build Terraform provider
Build Web Dashboard
Compose example (#35)
Footprint and benchmark (#43)
Install and app domains smoke (#518)
k6 health smoke (#40)
Logs, secrets, audit, identity and replica with real programs
Managed databases smoke (#511,
Micro-VM rootfs + smoke (#46)
Multi-node E2E (#37)
Patroni failover (#52)
PostgreSQL migrations and RLS
Railpack example builds (#18)
Sandboxes in containers and gVisor (#389)
Sandboxes in micro-VMs (#391)
Screenshots of every page (#601)
SDKs of the sandboxes (#416)
Security vulnerability scans
Upgrade smoke (N-1 → N)
Validate Protobuf Contracts
```

## Steps

1. Freeze `main`: only fixes for this list.
2. Try [#327](https://github.com/D2LE2/norix/issues/327) with real accounts. Run [#595](https://github.com/D2LE2/norix/issues/595) and the security checklist on the commit that will be released. Fix, and repeat, until everything passes.
3. In the release PR: write the date in `CHANGELOG.md`, complete this page, and wait until all of CI is green.
4. Merge it, and tag the merge commit **right after**: from the merge, the commands of the README point to `v1.0.0`.

   ```bash
   git fetch origin main && git tag -a v1.0.0 -m "Release v1.0.0" <merge commit> && git push origin v1.0.0
   ```

5. The [release workflow](../../.github/workflows/release.yml) builds, signs and publishes. Check that the release is not a prerelease, has the same 20 files as rc.1, and that a [signature is valid](../../README.md#verify-release-binaries-download--verify--run).
6. Install it on an empty server with the command of the README, deploy an app, delete it, and update an rc.1 to it.
7. Publish the website: `gh workflow run pages.yml --ref main`.
8. Close #327, #595, #470 and the milestone.

If step 5 fails before anything is published, run it again with `gh run rerun <run> --failed`. If the code needs a change, stop: a tag does not move. If a published version is wrong, do not move its tag: release 1.0.1.
