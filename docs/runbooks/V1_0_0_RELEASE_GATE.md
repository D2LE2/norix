# v1.0.0 release gate

🇪🇸 [Español](./V1_0_0_RELEASE_GATE.es.md)

What has to be true before the `v1.0.0` tag exists (#470). A row is `ready` only with a link that anyone can open. The tag needs every row `ready`, or a written reason to leave it for later.

**Last review:** 2026-12-27, on `main` after [#673](https://github.com/D2LE2/norix/pull/673).

## Trust and safety (Stage 0)

| Criterion | Evidence | State |
|---|---|---|
| No open issue with the label `stage/0` | [Search](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0): 0 | ready |
| Vulnerability scan without high or critical results | CI job *Security vulnerability scans*, on every change | ready |
| The [security checklist](./STAGE0_RC1_CHECKLIST.md) passes on the commit of the tag | Last run: 2026-12-25, for rc.1. Sign-in, tokens and network limits changed after it | **pending** |
| Each feature has an honest label | [Maturity table](../../VISION.md#3-honest-status-feature-maturity), [#354](https://github.com/D2LE2/norix/issues/354) | ready |

Nobody outside the project has reviewed the security. The README says so.

## It works on several servers and after an update (Stage 2)

| Criterion | Evidence | State |
|---|---|---|
| Three nodes in CI: deploy, empty one, kill the agent of another | CI job *Multi-node E2E*, [`test/multinode/smoke.sh`](../../test/multinode/smoke.sh), [#312](https://github.com/D2LE2/norix/issues/312) | ready |
| Update from the last published version | CI job *Upgrade smoke*, [`ci-upgrade-smoke.sh`](../../scripts/ci-upgrade-smoke.sh), [#313](https://github.com/D2LE2/norix/issues/313). It finds the last release by itself. It updates one panel, not the three nodes: that is in [#595](https://github.com/D2LE2/norix/issues/595) | ready |
| Published numbers of memory and limits | [Footprint](../user/footprint.md) and [scale limits](../user/scale-limits.md) | ready |
| Failures on purpose and all the templates | [Nightly run of 2026-12-27](https://github.com/D2LE2/norix/actions/runs/52104349757). Repeat it on the commit of the tag | ready |
| The same tests on real servers | [#595](https://github.com/D2LE2/norix/issues/595) | **pending** |
| The [walkthrough](../user/walkthrough.md) from an empty server | Last time with rc.1 ([#318](https://github.com/D2LE2/norix/issues/318)). Repeat it with this version | **pending** |

## The product

| Criterion | Evidence | State |
|---|---|---|
| New panel | [#602](https://github.com/D2LE2/norix/issues/602) | see the issue |
| One flow to create anything | [#321](https://github.com/D2LE2/norix/issues/321) | see the issue |
| Core features | [#343](https://github.com/D2LE2/norix/issues/343) | ready |
| Serverless functions | Left for v1.1.0: [#355](https://github.com/D2LE2/norix/issues/355). The maturity table says *Planned* | left for later |

**Experimental in 1.0.0:** sandboxes, Wasm, micro-VM (Cloud Hypervisor and Firecracker) and the SDKs. They can change without a 2.0.

## Decisions of the maintainer

| Decision | Why |
|---|---|
| Required checks in `main` | GitHub does not enforce any today. #470 asks for the multi-node and the upgrade jobs |
| Webhooks from before rc.1 stop working in v1.1.0 | The [guide](../user/deploying.md#github-push-webhook) says so, but 1.0.0 promises no breaks until 2.0. Remove them now, keep them, or announce the exception in the notes |

## Steps

1. Freeze `main`: only fixes for this list.
2. Run [#595](https://github.com/D2LE2/norix/issues/595) and the security checklist on the commit that will be released. Fix, and repeat, until everything passes.
3. In the release PR: write the date in `CHANGELOG.md`, complete this page, and wait until all of CI is green.
4. Merge it, and tag the merge commit **right after**: from the merge, the commands of the README point to `v1.0.0`.

   ```bash
   git fetch origin main && git tag -a v1.0.0 -m "Release v1.0.0" <merge commit> && git push origin v1.0.0
   ```

5. The [release workflow](../../.github/workflows/release.yml) builds, signs and publishes. Check that the release is not a prerelease, has the same 20 files as rc.1, and that a [signature is valid](../../README.md#verify-release-binaries-download--verify--run).
6. Install it on an empty server with the command of the README, deploy an app, delete it, and update an rc.1 to it.
7. Publish the website: `gh workflow run pages.yml --ref main`.
8. Close #595, #470 and the milestone.

If step 5 fails before anything is published, run it again with `gh run rerun <run> --failed`. If the code needs a change, stop: a tag does not move. If a published version is wrong, do not move its tag: release 1.0.1.
