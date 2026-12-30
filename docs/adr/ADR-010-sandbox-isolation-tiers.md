# ADR-010: Sandbox isolation tiers and no-silent-downgrade

## Status

**Proposed** (2026-11-27) · Deciders: maintainers · Related [ADR-009](./ADR-009-sandboxes-scope-and-releases.md), [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md), epic [#338](https://github.com/D2LE2/norix/issues/338), [#340](https://github.com/D2LE2/norix/issues/340), [#342](https://github.com/D2LE2/norix/issues/342)

> **Versions (2026-12-27):** v1.1.0 and v1.2.0 below follow the old distribution. The current one is in [ADR-009](./ADR-009-sandboxes-scope-and-releases.md#update-of-2026-12-27-new-distribution-of-the-versions).

## Context

Sandboxed code is **hostile by assumption** (agent-generated or user-supplied). Assets to protect: the host, other tenants' sandboxes, control-plane credentials, the cloud metadata service, and the internal network.

Hosts differ: many cheap VPS offer no nested KVM, so a micro-VM-only design shrinks the addressable market. Norix already schedules with a KVM filter for micro-VM workloads and can run short-lived sandbox guests via Cloud Hypervisor or Firecracker when assets are present — but maturity remains Experimental until [#340](https://github.com/D2LE2/norix/issues/340) / [#342](https://github.com/D2LE2/norix/issues/342).

## Decision

Define explicit tiers, selected by an `isolation` policy, **never silently downgraded**.

| Tier | Mechanism | Use | Availability |
|------|-----------|-----|--------------|
| **T1** | Hardened container (runc) | Trusted or low-risk code only | Everywhere Docker/nerdctl works |
| **T2** | Container + gVisor (`runsc`) | Untrusted code without KVM | Hosts with gVisor installed |
| **T3** | Micro-VM (Cloud Hypervisor) | Default for untrusted code with KVM | KVM hosts |
| **T4** | Micro-VM (Firecracker) | Optional; same backend interface | KVM hosts (first-class long-lived in **v1.2.0**; short-lived exec may exist earlier) |

1. **Policy values** per org / project / template:
   - `best-available` (default)
   - `require-gvisor`
   - `require-microvm`
   - `allow-container`

   `require-*` **fails scheduling** with a clear reason rather than falling back.

2. **Capability reporting.** Each agent advertises available runtimes and versions; the scheduler filters on them; the API returns why no node qualifies.

3. **Hardened baseline for all tiers:** seccomp profile, dropped capabilities, `no-new-privileges`, CPU/memory/PID/disk limits, no host mounts, no `docker.sock`, read-only rootfs where possible, per-sandbox network namespace, **host-enforced** network policy.

4. **Micro-VM specifics:** unprivileged VMM process where feasible, minimal device model, per-sandbox TAP, no shared host filesystem; Firecracker uses its jailer when long-lived (1.2.0).

5. **One sandbox API over all tiers** ([ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md)); callers do not code against a runtime.

6. **Honesty rule:** API and UI always show the **tier actually used**. Docs and CLI must not advertise a higher maturity than [`VISION.md`](../../VISION.md).

7. **Default when both T2 and T3 are available:** prefer **T3** (stronger boundary), unless policy says otherwise.

## Alternatives considered

| Option | Verdict |
|--------|---------|
| gVisor only | Weaker boundary than a dedicated guest kernel for the hardest threat models. |
| Kata Containers | Viable elsewhere; adds a large dependency and overlaps with our own VMM integration — out of scope for 1.x. |
| Silent fallback (e.g. require-microvm → container) | Rejected: hides risk from the operator and breaks multi-tenant threat assumptions. |

## Consequences

- Two real isolation options cover KVM and non-KVM hosts.
- Cost: conformance testing across backends and a hostile-workload suite in CI on a **KVM runner** (tracked under epic [#338](https://github.com/D2LE2/norix/issues/338)).
- Aligns with the honesty rule in [ADR-009](./ADR-009-sandboxes-scope-and-releases.md): no advertising `prefer-microvm` until the guest runs user argv.

## Open questions

- gVisor networking mode and performance impact for package-install-heavy workloads.
- Exact capability protobuf fields for agent advertisement (version strings vs feature flags).

## References

- [ADR-009](./ADR-009-sandboxes-scope-and-releases.md) · [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md)
- User: [`docs/user/sandboxes.md`](../user/sandboxes.md) · micro-VM: [`docs/user/microvm-isolation.md`](../user/microvm-isolation.md)
- Threat model: [`docs/threat-model-s19.md`](../threat-model-s19.md)
