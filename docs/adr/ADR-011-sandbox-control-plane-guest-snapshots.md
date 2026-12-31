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

## Update of 2026-12-29: the channel and the proxy in v1.1.0

Proposed, like the rest of this ADR, until the owner confirms it.

### The channel ([#398](https://github.com/D2LE2/norix/issues/398))

One WebSocket for each node, **opened by the agent** to the panel (`/api/agent/sandbox-ws`), with many streams inside. It is not Connect streaming, which point 5 preferred:

- A bidirectional stream of Connect needs HTTP/2 from end to end. The agent speaks HTTP/1.1, and many people have a proxy in front of the panel that does the same. A WebSocket goes through all of them, and the web terminal ([ADR-006](./ADR-006-node-web-shell.md)) already proves it on every installation.
- The node opens it, so it works behind a NAT and no port is open on the node.
- It is not a second RPC stack: the public API is still protobuf over Connect. Only the inside of this channel is new.

Rules of the channel:

- Create, start, stop and destroy are not orders: they change the state in PostgreSQL, and the list has it. A lost message is repaired by the next list. A command that lost its connection ends, and the client knows it.
- After a cut, the panel sends the complete list of what must exist, and the agent says what does exist. Both sides compare; neither one replays old messages.
- Each stream has its own window. A client that does not read stops its own stream, and not the others.
- The state is in PostgreSQL, and the reconciler decides. Without the channel nothing changes on the node, and each sandbox still ends at its time.

### The proxy ([#462](https://github.com/D2LE2/norix/issues/462))

**In the control plane.** Commands, files, terminals and ports go client → panel → node, by the id of the sandbox.

| | In the control plane | In a separate service or in the edge |
|---|---|---|
| Who can do what | The same check as the rest of the API | It has to be repeated, or trusted |
| To install | Nothing | One more program, with its certificate and its updates |
| Memory | No more process: the limit of 500 MiB counts | One more process |
| If it fails | The panel fails too; the sandboxes keep running | The data stops, the panel works |
| Traffic | Passes through the server of the panel | Can go directly to the node |

The cost is that the traffic of all the sandboxes passes through one server. [Measured](../user/load-tests.md#sandboxes): 139 commands in a second and 257 MiB/s on one machine, with 10 MiB more of memory for 100 open commands. If it stops being enough, the proxy can move: the clients only know the address of the panel, and the node only knows who it connects to. No measure asks for it today, so there is no prototype of the other option.

With several panels ([HA](../runbooks/POSTGRES_HA_FAILOVER.md)), a node is connected to one of them. In v1.1.0 only that one can reach its sandboxes; [#446](https://github.com/D2LE2/norix/issues/446) (v1.4.0) solves it.

## Open questions

| Question | Where it is decided |
|---|---|
| Protocol of the channel, and proxies in front of the panel | Answered above, [#398](https://github.com/D2LE2/norix/issues/398) |
| Format of the snapshots, and how to not save the same twice | [#427](https://github.com/D2LE2/norix/issues/427) (v1.4.0) |
| How many terminals and commands at once on each node | 8 terminals with a name in each sandbox and 128 in each node, with 128 KiB of output each ([#392](https://github.com/D2LE2/norix/issues/392)). For the rest, [#410](https://github.com/D2LE2/norix/issues/410) (v1.1.0) |
| Where the code of `norix-guest` is | [#391](https://github.com/D2LE2/norix/issues/391) (v1.3.0) |

## References

- [ADR-009](./ADR-009-sandboxes-scope-and-releases.md) · [ADR-010](./ADR-010-sandbox-isolation-tiers.md) · [ADR-004](./ADR-004-agent-auth.md) (node trust) · [ADR-003](./ADR-003-build-secrets.md)
- Epic [#338](https://github.com/D2LE2/norix/issues/338)
- Code touchpoints (today): `control-plane/internal/api/sandbox.go`, `control-plane/internal/db/sandboxes.go`, `agent/src/microvm.rs`, `proto/v1/sandbox.proto`
