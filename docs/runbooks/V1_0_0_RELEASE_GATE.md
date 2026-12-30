# v1.0.0 release gate

🇪🇸 [Español](./V1_0_0_RELEASE_GATE.es.md)

What has to be true before the `v1.0.0` tag exists (#470). A row is `ready` only with a link that anyone can open. The tag needs every row `ready`, or a written reason to leave it for later.

**Last review:** 2026-12-30, on `main` at `416fb85` ([#765](https://github.com/D2LE2/norix/pull/765)). "CI" is [its run on that commit](https://github.com/D2LE2/norix/actions/runs/52745977307): the 22 jobs passed.

## Trust and safety (Stage 0)

| Criterion | Evidence | State |
|---|---|---|
| No open issue with the label `stage/0` | [Search](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0): 0 | ready |
| Vulnerability scan without high or critical results | [CI](https://github.com/D2LE2/norix/actions/runs/52745977307), job *Security vulnerability scans* | ready |
| Security review of everything that changed since rc.1 | [#678](https://github.com/D2LE2/norix/issues/678): nothing critical or high is open. The old webhooks are gone and the dependencies are up to date | ready |
| The [security checklist](./STAGE0_RC1_CHECKLIST.md) passes on the commit of the tag | Last run: 2026-12-29, on `79432f5`, all `pass`. After it, the code of `main` changed: the database writes of the network, the domains and the deployments ([#744](https://github.com/D2LE2/norix/pull/744)), and the style of the panel ([#733](https://github.com/D2LE2/norix/issues/733)). The agent, the CLI and the installers did not. Repeat it on the final commit | **pending** |
| Each feature has an honest label | [Maturity table](../../VISION.md#3-honest-status-feature-maturity), [#354](https://github.com/D2LE2/norix/issues/354) | ready |

Nobody outside the project has reviewed the security. The README says so.

## It works on several servers and after an update (Stage 2)

| Criterion | Evidence | State |
|---|---|---|
| Three nodes in CI: deploy, empty one, kill the agent of another | [CI](https://github.com/D2LE2/norix/actions/runs/52745977307), job *Multi-node E2E*, [`test/multinode/smoke.sh`](../../test/multinode/smoke.sh), [#312](https://github.com/D2LE2/norix/issues/312) | ready |
| Update from the last published version | [CI](https://github.com/D2LE2/norix/actions/runs/52745977307), job *Upgrade smoke*, [`ci-upgrade-smoke.sh`](../../scripts/ci-upgrade-smoke.sh), [#313](https://github.com/D2LE2/norix/issues/313). It finds the last release by itself. It updates one panel, not the three nodes: that is in [#595](https://github.com/D2LE2/norix/issues/595) | ready |
| Published numbers of memory and limits | [Footprint](../user/footprint.md) and [scale limits](../user/scale-limits.md) | ready |
| Load: 32 nodes and 100 apps for an hour | [#679](https://github.com/D2LE2/norix/issues/679): 0 errors, and the memory of the panel does not grow. The nodes are simulated | ready |
| Failures on purpose and all the templates | [Nightly run of 2026-12-30](https://github.com/D2LE2/norix/actions/runs/52754288174), on `416fb85`. Repeat it on the commit of the tag | ready |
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
| Serverless functions | Left for v1.6.0: [#355](https://github.com/D2LE2/norix/issues/355). The maturity table says *Planned* | left for later |

**Experimental in 1.0.0:** sandboxes, Wasm, micro-VM (Cloud Hypervisor and Firecracker) and the SDKs. They can change without a 2.0.

## Decisions of the maintainer

| Decision | State |
|---|---|
| Required checks in `main` | Yes, on 2026-12-29. **Pending:** the account that administers the repository has to turn them on. GitHub does not enforce any today |
| Webhooks from before rc.1 | Solved in [#678](https://github.com/D2LE2/norix/issues/678): they stop working in 1.0.0. [What to do before you update](../UPGRADE.md#to-100) |
| Publish 1.0.0 | **Pending** |

The checks to require, in *Settings → Branches* or *Rules*. They are the ones that ran in each of five recent pull requests to `main` ([#751](https://github.com/D2LE2/norix/pull/751), [#752](https://github.com/D2LE2/norix/pull/752), [#754](https://github.com/D2LE2/norix/pull/754), [#760](https://github.com/D2LE2/norix/pull/760) and [#765](https://github.com/D2LE2/norix/pull/765)). Copy each line as it is: `Managed databases smoke (#511,` has no end because its name in `ci.yml` has a ` #`, which starts a comment.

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
Managed databases smoke (#511,
Micro-VM rootfs + smoke (#46)
Multi-node E2E (#37)
Patroni failover (#52)
PostgreSQL migrations and RLS
Railpack example builds (#18)
Screenshots of every page (#601)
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
