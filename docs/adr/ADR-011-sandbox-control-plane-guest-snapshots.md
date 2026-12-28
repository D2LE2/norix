# ADR-011: Sandbox control channel, guest agent, snapshots and network/credentials

## Status

**Proposed** (2026-11-27) · Deciders: maintainers · Related [ADR-009](./ADR-009-sandboxes-scope-and-releases.md), [ADR-010](./ADR-010-sandbox-isolation-tiers.md), epic [#338](https://github.com/D2LE2/norix/issues/338)

> **Versions (2026-12-27):** v1.1.0 and v1.2.0 below follow the old distribution. The current one is in [ADR-009](./ADR-009-sandboxes-scope-and-releases.md#update-of-2026-12-27-new-distribution-of-the-versions).

## Context

The current agent model (Heartbeat plus WatchDesired for long-lived workloads) suits desired/observed reconcile but is too slow and indirect for **"create → exec now"**. Sandbox operations are imperative and latency-sensitive; their output (stdout, files, PTY) is a **data stream**, not desired state alone.

Today Norix can create/list/destroy sandboxes and run one-shot commands (container warm pool or short-lived micro-VM exec on the CP when assets are configured). Missing for an E2B-class experience: an in-guest agent, a dedicated CP↔node stream, product snapshots, and host-enforced deny-by-default egress with credential isolation.

## Decision

### 1. Control channel and data plane

- Add a **dedicated bidirectional stream** between control plane and agent for sandbox operations (create, start, stop, snapshot, kill, status events), with idempotency keys, reconnect/resume and backpressure.
- Heartbeat / WatchDesired / reconcile **remain** for node health and long-lived workloads ([#44](https://github.com/D2LE2/norix/issues/44) faster reconcile does not replace this channel).
- The **reconciler stays the source of truth** for sandbox state (`creating`, `running`, `paused`, `stopping`, `stopped`, `failed`, `expired`); imperative requests set intent and the reconciler converges.
- **Data plane routing:** exec, file transfer, PTY and port traffic are routed by sandbox ID to the owning node through a proxy; the control plane authenticates, authorizes and maintains routing records. Postgres is the source of truth; an in-memory routing cache is sufficient initially (external store optional at scale).

### 2. Guest agent

- **`norix-guest`:** a static Rust binary inside the micro-VM, speaking protobuf over **vsock**, authenticated with a per-sandbox token injected at boot.
- Capabilities: exec (argv, env, cwd, stdin/out/err streaming, signals, exit code), PTY (resize, reattach), file operations, background processes, port forwarding, metrics.
- The **container / gVisor backend implements the same API** through an agent-side shim, so there is one sandbox API and one SDK surface ([ADR-010](./ADR-010-sandbox-isolation-tiers.md)).

### 3. Snapshots

- **v1.1.0:** filesystem snapshots (stop → snapshot → restore as a new sandbox), copy-on-write where possible, local storage with retention and per-tenant quotas.
- **v1.2.0:** memory + device-state snapshots using the VMM's snapshot/restore (verify support and limits on the supported Cloud Hypervisor version). **Templates are pre-booted snapshots**; creating a sandbox restores one. Hot pools hold restored VMs. Scheduler uses snapshot-cache affinity.
- **Post-restore hygiene is mandatory:** clock sync, RNG reseed, network identity reset (MAC/IP/hostname), and secrets injected **after** restore — never baked into templates or snapshots.
- Snapshots are encrypted at rest per tenant (reuse build-secrets key pattern where appropriate — [ADR-003](./ADR-003-build-secrets.md)) and subject to quotas and retention.

### 4. Network and credentials

- Egress is **deny by default**, enforced on the **host** (not in the guest), with allowlists by domain/CIDR/port, logging and audit.
- **v1.1.0:** scoped, short-lived credentials injected at claim time; no secrets in images/snapshots; log redaction.
- **v1.2.0:** a **credential-injecting egress proxy** for explicitly configured hosts, so credentials never enter the VM. TLS interception requires an explicit, documented CA and is **opt-in per host**.
- Preview URLs use the Caddy edge (`<sandbox>-<port>.<domain>`), with public / token / private modes and TTL.

### 5. Protocol choice (initial)

Prefer **Connect streaming** (same family as the rest of the control plane) for the control channel unless gateway constraints force a documented exception. Final choice is an open question below; do not introduce a second RPC stack without an ADR amendment.

## Alternatives considered

| Option | Verdict |
|--------|---------|
| Faster heartbeat polling only | Wastes resources; still lacks a proper data path for PTY/files. |
| Expose per-sandbox agent directly to clients | Simpler networking; bypasses authorization and tenancy — rejected. |
| Always-MITM egress proxy from day one | Strongest credential isolation; invasive; deferred and opt-in (1.2.0). |
| Put all sandbox exec only on the control plane process | Does not scale multi-node; conflicts with scheduler/tenancy story. |

## Consequences

- More moving parts (stream, proxy, guest agent, snapshot store), each independently testable.
- Single sandbox API protects SDK users from backend differences.
- Snapshot hygiene and secrets handling become **security-critical** review areas (extend [`docs/threat-model-s19.md`](../threat-model-s19.md) when implementing).
- Depends on honesty work in [#340](https://github.com/D2LE2/norix/issues/340) / [#342](https://github.com/D2LE2/norix/issues/342) before advertising micro-VM tiers as Beta.

## Open questions

- Stream protocol details (Connect streaming vs gRPC bidi) and reverse-proxy / Caddy compatibility.
- Snapshot storage format and dedupe strategy.
- Limits for concurrent PTY/exec streams per node.
- Whether `norix-guest` shares a crate with the node agent or is a separate binary repo path under `agent/` / `guest/`.

## References

- [ADR-009](./ADR-009-sandboxes-scope-and-releases.md) · [ADR-010](./ADR-010-sandbox-isolation-tiers.md) · [ADR-004](./ADR-004-agent-auth.md) (node trust) · [ADR-003](./ADR-003-build-secrets.md)
- Epic [#338](https://github.com/D2LE2/norix/issues/338)
- Code touchpoints (today): `control-plane/internal/api/sandbox.go`, `control-plane/internal/db/sandboxes.go`, `agent/src/microvm.rs`, `proto/v1/sandbox.proto`
