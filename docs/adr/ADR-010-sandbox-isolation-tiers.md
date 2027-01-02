# ADR-010: Sandbox isolation tiers and no-silent-downgrade

## Status

**Accepted** (2027-01-02, by the owner; proposed 2026-11-27) · Deciders: maintainers · Related [ADR-009](./ADR-009-sandboxes-scope-and-releases.md), [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md), epic [#338](https://github.com/D2LE2/norix/issues/338), [#340](https://github.com/D2LE2/norix/issues/340), [#342](https://github.com/D2LE2/norix/issues/342)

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

## Update of 2026-12-29: what v1.1.0 does

Accepted with the rest of this ADR.

- **Tiers in v1.1.0:** T1 (`container`) and T2 (`gvisor`). T3 comes with v1.3.0. Until then `require-microvm` is refused with its reason, and never runs in another tier.
- **`best-available` means gVisor when some node has it, and a container when none has it.** The answer always says which tier the sandbox has. In [hosted mode](../user/hosted-mode.md), where people who do not know each other share the nodes, `best-available` works as `require-gvisor`: there, a container is not enough.
- **What an agent announces ([#387](https://github.com/D2LE2/norix/issues/387)):** the names of its tiers (`container`, `gvisor`) and the version of `runsc`. A tier is announced only after it has run a container of test, because an installed program is not a program that works.
- **The network of gVisor ([#389](https://github.com/D2LE2/norix/issues/389)):** its own network stack (`netstack`, the default). `--network=host` would give the sandbox the network stack of the kernel, which is what gVisor is there to hide. It is slower for many small packages; [#420](https://github.com/D2LE2/norix/issues/420) has the numbers.

## Update of 2026-12-31: T3 is there

`microvm` is offered by a node with KVM, systemd and the hypervisor of `scripts/microvm/fetch.sh`, after it started one and ran a program in it. `best-available` takes it first, then gVisor, then a container (not in hosted mode). `require-microvm` gets it or an error; `require-gvisor` gets gVisor and nothing else. It is **Beta**: it was tried in CI and not on real servers.

## Open questions

| Question | Where it is decided |
|---|---|
| Network mode of gVisor and its cost | Answered above, [#389](https://github.com/D2LE2/norix/issues/389) |
| Fields that an agent announces | Answered above, [#387](https://github.com/D2LE2/norix/issues/387) |

## References

- [ADR-009](./ADR-009-sandboxes-scope-and-releases.md) · [ADR-011](./ADR-011-sandbox-control-plane-guest-snapshots.md)
- User: [`docs/user/sandboxes.md`](../user/sandboxes.md) · micro-VM: [`docs/user/microvm-isolation.md`](../user/microvm-isolation.md)
- Threat model: [`docs/threat-model-s19.md`](../threat-model-s19.md)
