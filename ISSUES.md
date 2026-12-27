# Norix — how to find work

The canonical backlog is **[GitHub Issues](https://github.com/D2LE2/norix/issues)**. This file only explains how the backlog is organised. It deliberately contains no issue lists, so it cannot go stale. Comment on an issue before starting large work, then branch from **`main`** and open the PR against **`main`**.

Spanish contributor guide: [`CONTRIBUTING.es.md`](CONTRIBUTING.es.md) · English: [`CONTRIBUTING.md`](CONTRIBUTING.md) · Product maturity: [`VISION.md`](VISION.md).

---

## Milestones

| Milestone | Goal |
|---|---|
| [`v1.0.0-rc.1`](https://github.com/D2LE2/norix/milestone/2) | Usable platform without ghost resources, honest maturity matrix, dense UX, minimum E2E gates. Tracking epic: [#291](https://github.com/D2LE2/norix/issues/291). |
| [`v1.0.0`](https://github.com/D2LE2/norix/milestone/3) | First stable version: core features finished, new panel. Checklist: [`V1_0_0_RELEASE_GATE.md`](docs/runbooks/V1_0_0_RELEASE_GATE.md) ([#470](https://github.com/D2LE2/norix/issues/470)). |
| [`v1.1.0`](https://github.com/D2LE2/norix/milestone/4) | Serverless Functions ([#355](https://github.com/D2LE2/norix/issues/355)), Git provider apps ([#327](https://github.com/D2LE2/norix/issues/327)) and sandboxes: useful, honest, isolated ([ADR-009](docs/adr/ADR-009-sandboxes-scope-and-releases.md)). Epic: [#383](https://github.com/D2LE2/norix/issues/383) (`SBX-100`). Parent: [#338](https://github.com/D2LE2/norix/issues/338). |
| [`v1.2.0`](https://github.com/D2LE2/norix/milestone/5) | Sandboxes: fast, persistent, integrated ([ADR-009](docs/adr/ADR-009-sandboxes-scope-and-releases.md)). Epic: [#422](https://github.com/D2LE2/norix/issues/422) (`SBX-200`). |

## Epics

| Epic | Scope |
|---|---|
| [#291](https://github.com/D2LE2/norix/issues/291) | Path to `1.0.0-rc.1` |
| [#343](https://github.com/D2LE2/norix/issues/343) | Stabilise core platform features (teams, nodes, domains, databases, mesh, ops, previews, CLI, MCP, variables) |
| [#338](https://github.com/D2LE2/norix/issues/338) | Stabilise sandboxes, Wasm and micro-VM runtimes (rc.1 honesty); parent of sandbox release epics |
| [#383](https://github.com/D2LE2/norix/issues/383) | Sandboxes **v1.1.0** (`SBX-100`) — Useful, honest, isolated |
| [#422](https://github.com/D2LE2/norix/issues/422) | Sandboxes **v1.2.0** (`SBX-200`) — Fast, persistent, integrated |
| [#333](https://github.com/D2LE2/norix/issues/333) | Terraform provider to Stable |
| [#321](https://github.com/D2LE2/norix/issues/321) | "New resource" / "Choose a resource" flow in the dashboard |
| [#355](https://github.com/D2LE2/norix/issues/355) | Serverless Functions (Wasm + scale-to-zero) |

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
