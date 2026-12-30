# Norix — how to find work

The canonical backlog is **[GitHub Issues](https://github.com/D2LE2/norix/issues)**. This file only explains how the backlog is organised. It deliberately contains no issue lists, so it cannot go stale. Comment on an issue before starting large work, then branch from **`main`** and open the PR against **`main`**.

Spanish contributor guide: [`CONTRIBUTING.es.md`](CONTRIBUTING.es.md) · English: [`CONTRIBUTING.md`](CONTRIBUTING.md) · Product maturity: [`VISION.md`](VISION.md).

---

## Milestones

| Milestone | Goal |
|---|---|
| [`v1.0.0`](https://github.com/D2LE2/norix/milestone/3) | Stable and secure: an option to run nothing from users on the server of the panel, security review, load test, backups of volumes, scheduled jobs. Checklist: [`V1_0_0_RELEASE_GATE.md`](docs/runbooks/V1_0_0_RELEASE_GATE.md) ([#470](https://github.com/D2LE2/norix/issues/470)). |
| [`v1.1.0`](https://github.com/D2LE2/norix/milestone/4) | Sandboxes for AI agents on the nodes, isolated with gVisor (beta) ([ADR-009](docs/adr/ADR-009-sandboxes-scope-and-releases.md)). |
| [`v1.2.0`](https://github.com/D2LE2/norix/milestone/5) | Teams, integrations and Terraform. Epic: [#333](https://github.com/D2LE2/norix/issues/333). |
| [`v1.3.0`](https://github.com/D2LE2/norix/milestone/6) | Sandboxes in micro-VMs. Epic: [#383](https://github.com/D2LE2/norix/issues/383). |
| [`v1.4.0`](https://github.com/D2LE2/norix/milestone/7) | Fast sandboxes at scale. Epic: [#422](https://github.com/D2LE2/norix/issues/422). |
| [`v1.5.0`](https://github.com/D2LE2/norix/milestone/8) | AI agents in production. Epic: [#478](https://github.com/D2LE2/norix/issues/478). |
| [`v1.6.0`](https://github.com/D2LE2/norix/milestone/9) | Serverless functions. Epic: [#355](https://github.com/D2LE2/norix/issues/355). |
| [`Later`](https://github.com/D2LE2/norix/milestone/10) | Not planned for a version yet. |

The milestones were reorganized on 2026-12-27. If the text of an issue names another version, its milestone is the valid one.

## Epics

| Epic | Scope |
|---|---|
| [#333](https://github.com/D2LE2/norix/issues/333) | **v1.2.0**: Terraform provider to Stable |
| [#338](https://github.com/D2LE2/norix/issues/338) | **v1.3.0**: sandboxes and micro-VM runtimes; parent of the sandbox epics |
| [#383](https://github.com/D2LE2/norix/issues/383) | **v1.3.0** (`SBX-100`): sandboxes in micro-VMs. The part with gVisor is in v1.1.0 |
| [#422](https://github.com/D2LE2/norix/issues/422) | **v1.4.0** (`SBX-200`): fast and persistent sandboxes |
| [#478](https://github.com/D2LE2/norix/issues/478) | **v1.5.0**: platform to run AI agents |
| [#355](https://github.com/D2LE2/norix/issues/355) | **v1.6.0**: serverless functions (Wasm + scale-to-zero) |

## Useful filters

| What | Link |
|---|---|
| Release blockers (P0) | [`priority/P0`](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Apriority%2FP0) |
| Security and trust | [`area/security`](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Aarea%2Fsecurity) · [`stage/0`](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0) |
| Confirmed bugs | [`type/bug`](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Atype%2Fbug) |
| Good first issues | [`good first issue`](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3A%22good+first+issue%22) |

## Labels

| Family | Values | Meaning |
|---|---|---|
| `priority/*` | `P0` … `P3` | P0 = release blocker (trust, safety, data loss). P1 = needed for the milestone. P2 = confidence and UX. P3 = differentiation. |
| `area/*` | `control-plane`, `agent`, `web`, `cli`, `sdk`, `installer`, `ci`, `docs`, `security`, `sandbox` | Component the change touches. |
| `sandbox/*` | `runtime`, `guest`, `network`, `snapshots`, `api`, `sdk`, `cli`, `ui`, `security`, `obs`, `docs`, `integration` | Sandbox sub-area (use with `area/sandbox`). |
| `type/*` | `bug`, `feature`, `hardening` | Kind of work. `hardening` = tests, limits and docs needed to call a feature Stable. |
| `size/*` | `S`, `M`, `L`, `XL` | Rough effort: S ≈ a day, M ≈ a few days, L ≈ a week or more, XL = epic. |
| `stage/*` | `0` … `4` | Roadmap stage from [`VISION.md`](VISION.md) (0 = trust and safety). |

## How to pick work

1. **Security / P0** if you know the Go control plane or the installer shell scripts.
2. **good first issue** for docs and small, well-scoped fixes.
3. **P1 issues in the current milestone** for user-visible impact.

Every issue states its current state in the repo, acceptance criteria and how to test it. If what you find in the code contradicts the issue, say so in a comment: issues are verified against `main` during triage, but the code moves.
