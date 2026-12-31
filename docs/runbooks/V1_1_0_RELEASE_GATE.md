# v1.1.0 release gate

🇪🇸 [Español](./V1_1_0_RELEASE_GATE.es.md)

What has to be true before the `v1.1.0` tag exists (#740). A row is `ready` only with something that anyone can open or run. The tag needs every row `ready`, or a written reason to leave it for later. Only a maintainer tags and publishes.

> **Since 2026-12-30 this is part of 1.0.0**, not a version of its own. Where this page says `v1.1.0`, read `v1.0.0` (#470).

**Last review:** 2026-12-30, on `develop`, before it reached `main`.

## The sandboxes

| Criterion | Evidence | State |
|---|---|---|
| A command runs on a node, in gVisor, from the API, the CLI, both SDKs and MCP | [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh), in the CI job *Multi-node E2E* | ready |
| The same from the panel | The screens need a yes: [#415](https://github.com/D2LE2/norix/issues/415), [#647](https://github.com/D2LE2/norix/issues/647) | **pending** |
| Never less isolation than was asked | `TestChooseSandboxNode`, `TestLiveSandboxIsolationIsNeverLower` | ready |
| Without permission: no internet, panel, nodes or other sandboxes | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet`, `TestLiveSandboxesDoNotSeeEachOther` | ready |
| Hostile code, in CI, with gVisor | `TestLiveHostile…`, since 2026-12-30: before, a filter of the script left them out, [threat model](../threat-model-sandboxes.md). What needs KVM is for 1.3.0 | ready |
| They end and leave nothing, also if the agent starts again | [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh) | ready |
| The guides say what is not protected | [Sandboxes](../user/sandboxes.md#what-it-does-not-protect) | ready |
| It is announced as **beta** | [Guide](../user/sandboxes.md), [maturity table](../../VISION.md#3-honest-status-feature-maturity), panel and CLI | ready |

## The same in every version

| Criterion | Evidence | State |
|---|---|---|
| All the issues of the milestone closed, or moved with a reason | [Milestone](https://github.com/D2LE2/norix/milestone/4) | **pending** |
| Security review of everything that changed since 1.0.0 | The code of the sandboxes in the panel and in the agent was read on 2026-12-30: nothing critical or high, and five smaller defects, fixed with their tests. The CLI, the SDKs, the tools of the assistants, the coding agents and the installer of gVisor were read the same day: one smaller defect, fixed with its test. Still to do: everything again on the commit of the tag, with the [checklist](./STAGE0_RC1_CHECKLIST.md). Nobody from outside has done one ([#476](https://github.com/D2LE2/norix/issues/476)) | **pending** |
| Load test, not worse than 1.0.0 | [Sandboxes](../user/load-tests.md#sandboxes): measured. The one of an hour, on the commit of the tag | **pending** |
| Panel, agent and PostgreSQL under 500 MiB | CI job of the footprint, on every change | ready |
| Update from 1.0.0 with apps and data, and back | CI job *Upgrade smoke*, once `v1.0.0` is published | **pending** |
| The panel works with agents of 1.0.0 | `NORIX_AGENT_BIN=<agent of 1.0.0> test/smoke/image-cleanup.sh`: deploys, cleans and goes back. The page says that no server can create sandboxes. Repeat it with the published agent | **pending** |
| Real servers, amd64 and arm64, with the installer | Not done | **pending** |
| No guide promises more than what was tested | [Maturity table](../../VISION.md#3-honest-status-feature-maturity) | ready |

## Decisions of the maintainer

They are in one comment of [#740](https://github.com/D2LE2/norix/issues/740).

## Steps

1. Decide the screens and finish them, or write why they wait.
2. Do every `pending` row on the commit that will be released.
3. In the release PR: `VERSION`, the date in `CHANGELOG.md`, and this page complete. Wait until all of CI is green.
4. Merge it and tag the merge commit, as in 1.0.0.
5. The SDKs are not published by this. To do it, choose the names and the accounts in PyPI and npm first.
