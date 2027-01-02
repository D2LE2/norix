# ADR-009: Sandboxes in Norix — scope, positioning and release plan

## Status

**Accepted** (2027-01-02, by the owner; proposed 2026-11-27) · Deciders: maintainers · Anchor epic [#338](https://github.com/D2LE2/norix/issues/338) · Related [#340](https://github.com/D2LE2/norix/issues/340), [#342](https://github.com/D2LE2/norix/issues/342)

Companion ADRs: [ADR-010](./ADR-010-sandbox-isolation-tiers.md) (isolation) · [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md) (channel, guest agent, snapshots, network)

> **Numbering note:** [ADR-008](./ADR-008-idle-apps.md) is for the apps that stop without visits (issue #356 / plan Fase 10). Sandbox ADRs start at **009**.

## Update of 2026-12-31: all of v1.3.0 and v1.4.0 is in v1.0.0

The owner decided it: micro-VMs, snapshots, templates, pause, fork, scheduling, metering and the egress proxy are part of **v1.0.0**. On 2027-01-02 what was v1.5.0 (agents) joined it too, without the GPU. Read `v1.0.0` where this page, ADR-010 and ADR-011 say v1.3.0 or v1.4.0. v1.5.0, v1.6.0 and Later do not change. What was only tried in CI, and not on real servers, is at most Beta.

## Update of 2026-12-30: the gVisor part ships in v1.0.0

Everything that the table below gives to **v1.1.0**, and all of v1.2.0 (teams, integrations and Terraform), is now part of **v1.0.0**. Read `v1.0.0` where this page and ADR-010 and ADR-011 say v1.1.0 for that work. It is still beta.

## Update of 2026-12-27: new distribution of the versions

The sandboxes are now spread over more, smaller versions. **Where the text below names v1.1.0 or v1.2.0, this table is the valid one**, and the milestone of each issue decides. The rest of the decision does not change.

| Version | What it has | Text below |
|---|---|---|
| [**v1.1.0**](https://github.com/D2LE2/norix/milestone/4) | Sandboxes for AI agents on the nodes, isolated with gVisor (beta): API, CLI, SDKs, MCP and panel; internet closed by default; addresses for their ports; limits for each team | v1.1.0, without micro-VMs |
| [**v1.3.0**](https://github.com/D2LE2/norix/milestone/6) | Micro-VMs, filesystem snapshots, persistent volumes, recovery and the minimal E2B facade | v1.1.0 |
| [**v1.4.0**](https://github.com/D2LE2/norix/milestone/7) | Fast and at scale: memory snapshots, prebuilt templates, fork, scheduling, metering and the egress proxy that adds credentials | v1.2.0 |
| [**v1.5.0**](https://github.com/D2LE2/norix/milestone/8) | Agents in production: code interpreter, browser and adapters for agent frameworks | v1.2.0 |
| [**Later**](https://github.com/D2LE2/norix/milestone/10) | GPU, desktop and Firecracker for long-lived sandboxes | v1.2.0 or stretch |

v1.2.0 (teams, integrations and Terraform) and v1.6.0 (serverless functions) have no work of this ADR. The release gate of point 4 is split in the same way: the isolation with gVisor is needed for v1.1.0, and micro-VMs become Beta only with the gate of v1.3.0 ([#421](https://github.com/D2LE2/norix/issues/421)).

## Context

AI agents need a place to run generated code: install packages, run tests, start servers, browse, and keep state between steps. The category has matured quickly. Comparable offerings (E2B, Vercel Sandbox, Cloudflare Sandbox SDK, Modal, Daytona and several self-hosted projects) converge on the same capabilities: fast creation, exec with streaming and PTY, file operations, exposed ports, snapshots and persistence, network policy, credential isolation, quotas and metering. Isolation differs: Firecracker micro-VMs (E2B, Vercel), micro-VM-per-instance (Cloudflare), gVisor (Modal), Kata/gVisor (others). E2B's runtime is open source, so "self-hosted sandboxes" alone is not a differentiator.

**What Norix already has (as of this ADR):**

- Multi-node scheduler with a KVM filter, Postgres RLS multi-tenancy, RBAC and quotas, Caddy edge with wildcard support, Rust agent, typed protobuf API.
- Sandboxes as a resource: API + CLI (`RunSandbox`, create/exec/destroy), TTL/GC, container warm pool, egress modes, dashboard UI ([#50](https://github.com/D2LE2/norix/issues/50), closed).
- Micro-VM paths for **short-lived sandbox exec** on the control plane when kernel/rootfs assets are configured (`execSandboxMicroVM` / Cloud Hypervisor and Firecracker in `control-plane/internal/api/sandbox.go`), and for **workload** reconcile on the agent (`agent/src/microvm.rs`).

**What is still Experimental / incomplete:**

- Guest does not reliably run the caller's command / OCI entrypoint ([#340](https://github.com/D2LE2/norix/issues/340), [#342](https://github.com/D2LE2/norix/issues/342)).
- No in-guest agent (`norix-guest`), no product-grade snapshot/restore, no dedicated low-latency control channel for sandboxes (heartbeat + WatchDesired suit long-lived workloads, not "create → exec now").
- Maturity labels in [`VISION.md`](../../VISION.md) already mark Micro-VM (CH/Firecracker) as Experimental; advertising must not exceed that.

## Decision

1. **Sandboxes are a first-class resource of the Norix control plane**, not a separate product. Positioning: *apps and AI-agent sandboxes under one scheduler, one tenancy model and one edge.* We do not aim for feature-by-feature parity with E2B; we offer an **optional compatibility facade** for adoption.
2. **"Full sandbox for AI agents"** means the capability set below, delivered across **v1.1.0** and **v1.2.0** (after `v1.0.0` / rc.1 reliability work):
   - Lifecycle: create, start, stop, pause, resume, kill, TTL, idle timeout.
   - Execution: sync and streaming exec, background processes, PTY.
   - Files: read, write, list, upload, download.
   - Network: egress policy (deny by default), exposed ports and preview URLs, credential isolation.
   - State: filesystem snapshots → persistent volumes → memory snapshots, templates, fork (see release split).
   - Isolation tiers with explicit policy ([ADR-010](./ADR-010-sandbox-isolation-tiers.md)).
   - Tenancy: quotas, RBAC, audit, metering.
   - Interfaces: API, CLI, dashboard, SDKs, optional E2B-compatible facade, MCP tools, framework adapters.
   - Agent-specific modes: code interpreter, browser; desktop is stretch.
3. **Release plan**

   | Release | Theme | Outcomes |
   |---------|--------|----------|
   | **v1.1.0** | Useful, honest, isolated | One sandbox API over container/gVisor and micro-VM; guest agent; dedicated control channel; hardened baseline; deny-by-default egress; preview URLs; **filesystem** snapshots; quotas; observability; CLI + SDKs (TS, Python); **minimal** E2B facade; hostile-workload suite; published latency benchmarks. Micro-VM → **Beta** only if the release gate passes. |
   | **v1.2.0** | Fast, persistent, integrated | Memory + device-state snapshots; templates as pre-booted snapshots; restore-based create + hot pools; post-restore hygiene; snapshot-aware scheduling; pause/resume; fork; Firecracker as first-class long-lived backend; credential-injecting egress proxy; code-interpreter + browser modes; MCP + framework adapters; metering; scale/HA; external security review. Micro-VM → **Stable** only after the 1.2.0 gate. |

4. **v1.1.0 release gate (must ship vs may slip)**

   | Must for 1.1.0 / Beta candidacy | May slip to 1.2.0 without blocking 1.1.0 tag |
   |--------------------------------|-----------------------------------------------|
   | Honest maturity + `#340` fixed or `prefer-microvm` not advertised | Memory snapshots, fork, hot pools |
   | Guest agent + one API over T1/T2/T3 ([ADR-010](./ADR-010-sandbox-isolation-tiers.md), [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md)) | Full Firecracker long-lived parity |
   | Dedicated control channel for sandbox ops | Credential-injecting egress proxy (MITM) |
   | Deny-by-default egress (host-enforced) + preview URL pattern | Browser / desktop modes |
   | Filesystem snapshots (stop → snapshot → restore-as-new) | MCP + framework adapters |
   | Quotas, audit, hostile-workload suite on KVM CI | Published SLA-style latency targets (benchmarks still required) |
   | Minimal E2B-compatible facade (create/exec/files) | Broad SDK surface area |

5. **Maturity labels are binding.** Experimental / Beta / Stable follow [`VISION.md`](../../VISION.md). Nothing is advertised (UI, CLI, docs, README) above its label. In particular **`prefer-microvm` is not advertised** until the micro-VM runs the user's command ([#340](https://github.com/D2LE2/norix/issues/340)).
6. **Prerequisite.** Lifecycle and reliability P0 for `v1.0.0-rc.1` / `v1.0.0` (notably [#315](https://github.com/D2LE2/norix/issues/315) → [#293](https://github.com/D2LE2/norix/issues/293) → [#292](https://github.com/D2LE2/norix/issues/292)) lands before sandbox work consumes the same maintainers on shared paths (`agent/src/runtime.rs`, delete/reconcile). Sandbox issues for 1.1.0 may start in parallel **only** where they do not contend for those files.

## Non-goals

- Replacing hyperscaler sandbox services or building a hosted SaaS in this repository.
- GPU sandboxes as a 1.x commitment (experimental probe at most in 1.2.0).
- Memory snapshots, fork, and Firecracker-as-default long-lived backend in 1.1.0.
- A new SDK ecosystem for agent frameworks; we adapt to existing ones.
- Competing as "another E2B clone"; the differentiator is **apps + sandboxes** under one platform.

## Alternatives considered

| Option | Verdict |
|--------|---------|
| Separate sandbox product/repo | Rejected: duplicates tenancy, scheduling and edge; removes the differentiator. |
| Micro-VM only | Rejected: excludes hosts without KVM; delays a useful release. |
| Container only | Rejected: weak isolation for untrusted multi-tenant agent code. |
| Embed / wrap E2B's runtime as the architecture | Possible later as an **interop** option; not the core architecture (would bypass our scheduler and tenancy). |

## Consequences

- **Positive:** one coherent story; reuse of scheduler, tenancy, edge; early usable release; honest maturity.
- **Negative:** large scope; guest agent, snapshot pipeline and (later) egress proxy are substantial; KVM-capable CI is required for the hostile suite.
- **Risk:** maintainer bandwidth. Mitigation: strict 1.1.0 gate table above; good-first/help-wanted for SDKs, docs, demos and adapters under epic [#338](https://github.com/D2LE2/norix/issues/338).

## Success metrics (measure first, then publish targets)

- Create → first-exec latency (cold and warm), p50/p95.
- Sandboxes per node at fixed memory.
- Resume/restore latency (1.2.0).
- Failed-create rate; escape/hostile-workload suite pass rate.
- Time to detect and reap orphaned sandboxes.

## Open questions

| Question | Where it is decided |
|---|---|
| Oldest supported Cloud Hypervisor, and the limits of its snapshots | Answered in [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md#update-of-2026-12-31-the-version-of-cloud-hypervisor), [#461](https://github.com/D2LE2/norix/issues/461) |
| The proxy of the data: in the control plane or in a separate service | Answered in [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md#update-of-2026-12-29-the-channel-and-the-proxy-in-v110), [#462](https://github.com/D2LE2/norix/issues/462) |
| Which agent frameworks first | [#442](https://github.com/D2LE2/norix/issues/442) (v1.5.0) |

Issues that came after this ADR: the gate of v1.0.0 ([#470](https://github.com/D2LE2/norix/issues/470)), the KVM runner of the CI ([#471](https://github.com/D2LE2/norix/issues/471)), the compatibility of the guest protocol ([#472](https://github.com/D2LE2/norix/issues/472)) and the external security review ([#476](https://github.com/D2LE2/norix/issues/476)).

## References

- Epic [#338](https://github.com/D2LE2/norix/issues/338) · honesty bugs [#340](https://github.com/D2LE2/norix/issues/340), [#342](https://github.com/D2LE2/norix/issues/342)
- User docs: [`docs/user/sandboxes.md`](../user/sandboxes.md) · [ES](../user/es/sandboxes.md)
- Plan: [`docs/PLAN_DE_TRABAJO_ISSUES.md`](../PLAN_DE_TRABAJO_ISSUES.md) (sandbox stabilize after agent runtime P0)
- Maturity: [`VISION.md`](../../VISION.md)
