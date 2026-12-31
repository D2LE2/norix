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

With several panels ([HA](../runbooks/POSTGRES_HA_FAILOVER.md)), a node is connected to one of them. In v1.1.0 only that one can reach its sandboxes; with [#446](https://github.com/D2LE2/norix/issues/446), the others reach it through that one: a link between two panels speaks the same messages as a node, and the panel in the middle only changes the numbers of the streams. Where each node is, is a row in PostgreSQL that is good for a minute.

## Update of 2026-12-31: the version of Cloud Hypervisor

Proposed, like the rest of this ADR, until the owner confirms it. It answers [#461](https://github.com/D2LE2/norix/issues/461).

- **Oldest version: v54.** It is the first one that promises that a copy of the memory works in the next two versions, that has a VM Generation ID (a restored kernel knows that it is a copy), and that restores the memory copy-on-write.
- **The one that Norix downloads and tests: v55.0**, with the guest kernel 7.2.8 that the project publishes (`ch-release-v7.2.8-20261223`). Their versions and checksums are in [`scripts/microvm/fetch.sh`](../../scripts/microvm/fetch.sh). There is no "latest": a new version is a change in that file, after measuring it.
- **Firecracker** is Experimental and frozen.

Measured in the CI of GitHub (4 processors, KVM inside a virtual machine) with [`test/microvm/measure.py`](../../test/microvm/measure.py). They are for comparing: a real server is faster. A guest with 1 processor and 256 MiB, that wrote 40 MiB; the median and the worst of 25:

| Version | Cold start | Save | Restore: copy | On demand | Copy-on-write | Memory of ten restored: copy | Copy-on-write |
|---|---|---|---|---|---|---|---|
| v53.1 | 120 / 131 ms | 162 ms | 50 / 59 ms | 51 / 81 ms | it does not have it | 2573 MiB | |
| v54.2 | 118 / 134 ms | 164 ms | 51 / 67 ms | 51 / 92 ms | 34 / 44 ms | 2573 MiB | 47 MiB |
| v55.0 | 124 / 201 ms | 164 ms | 57 / 75 ms | 74 / 131 ms | 49 / 58 ms | 2575 MiB | 50 MiB |

Firecracker v1.19.0, on another day with the same kernel and guest, next to Cloud Hypervisor v55.0:

| | Cold start | Memory of one | Save | Restore copy-on-write | Ten restored |
|---|---|---|---|---|---|
| Cloud Hypervisor v55.0 | 121 / 129 ms | 102 MiB | 163 ms | 42 / 84 ms | 50 MiB |
| Firecracker v1.19.0 | 208 / 224 ms | 93 MiB | 633 ms | 34 / 87 ms | 39 MiB |

Nothing here is a reason to change the choice of the owner: Cloud Hypervisor is the main one.

| Saved with | Restored in v53.1 | in v54.2 | in v55.0 |
|---|---|---|---|
| v53.1 | yes | yes | yes |
| v54.2 | no | yes | yes |
| v55.0 | no | no | yes |

What follows from it, and from [its documentation](https://github.com/cloud-hypervisor/cloud-hypervisor/blob/v55.0/docs/snapshot_restore.md):

| Limit | What Norix does |
|---|---|
| A copy does not go back to an older version | A node says its version. A copy only goes to a node with the same one, or one or two newer |
| The memory of a copy-on-write restore is the file, for as long as the micro-VM runs | The file is never changed, and it is not deleted while somebody uses it |
| Connections of vsock end with a restore | The agent connects again |
| A copy has the random numbers, the clock, the address and the secrets of its origin | They change before anybody uses it ([#426](https://github.com/D2LE2/norix/issues/426)) |
| The hypervisor is not hardened against a guest that wants to stop it | It is only its own sandbox. Limits of memory, processor and tasks, a user of its own and a file system of its own, from outside |

## Update of 2026-12-31: the micro-VM and its guest

Proposed, like the rest of this ADR, until the owner confirms it. It is what [#391](https://github.com/D2LE2/norix/issues/391), [#396](https://github.com/D2LE2/norix/issues/396) and [#397](https://github.com/D2LE2/norix/issues/397) built.

- **`norix-guest` is the first program of the micro-VM**, in the first file system that the hypervisor gives to the kernel. It is not in the image, so an image cannot replace it, and an image works as it is. It is inside the agent (`agent/build.rs`): both have the same version. Its code is in [`guest/`](../../guest).
- **Two disks.** The image, only to read, one file for all the micro-VMs that use it, with the digest as its name; and a disk with what the sandbox changed, that has its size. `overlayfs` in the guest puts them together. So a sandbox starts without copying its image, and its disk cannot grow.
- **The protocol is frames with JSON, and not protobuf**, which point 2 preferred. One connection of vsock for each request, a byte for the kind and four for the size. The agent has no protobuf inside, the messages are small, and the output of the programs goes as it is. Both sides are the same library.
- **No token at the start.** The guest answers only to the host (vsock says who calls), and the programs of the sandbox cannot call it. A token would be in the memory or in the command line of the guest, where they could look for it.
- **The programs have the same permissions as in a container** of Norix (six capabilities, `no-new-privileges`, no devices, 512 processes): the kernel of the guest is one more barrier and not the only one.
- **The hypervisor is a service of systemd** with a user, a file system and limits of its own: it sees its two disks, `/dev/kvm` and its network card. It goes on when the agent stops, and the next agent finds it. A server without systemd does not offer micro-VMs.
- **The network is the one of the other sandboxes**, with the same rules in the node. The bridge does not pass anything from one card to another, and each card can only use its address. The guest is not trusted for any of it.

### Copies, pause and fork

Built in [#403](https://github.com/D2LE2/norix/issues/403), [#423](https://github.com/D2LE2/norix/issues/423), [#426](https://github.com/D2LE2/norix/issues/426), [#429](https://github.com/D2LE2/norix/issues/429) and [#430](https://github.com/D2LE2/norix/issues/430).

- **A copy of files** is the second disk of a micro-VM, or an image of Docker for the others. Before it, the guest writes everything and stops writing (`FIFREEZE`), so the disk is complete.
- **A copy of memory** adds what Cloud Hypervisor saves. Its disk is copied while the micro-VM is stopped, so the two belong together.
- **The memory is restored copy-on-write**, from the same file for all: ten micro-VMs of the same copy share it. The file is linked in the folder of each one, so it lives as long as its last user.
- **A new identity before anybody can use it.** The node gives another card and drops what leaves with the old address. The guest gets the clock, new random numbers, name, address of its card, IP, `machine-id` and `boot_id`, and forgets its token. Only then the sandbox is `running`. The kernel also learns from the VM Generation ID that it is a copy.
- **A memory with secrets is not copied for others.** To clean the memory of programs that we do not know is not possible. A pause is of the same sandbox, and it is allowed.
- **No encryption in the disk of the node.** Point 3 asked for it. The memory has to be a plain file to be shared, and who can read the disk of the node is root there, who can also read the memory of its sandboxes. What leaves the node is encrypted ([#427](https://github.com/D2LE2/norix/issues/427)).

### The version of the protocol ([#472](https://github.com/D2LE2/norix/issues/472))

A guest says which versions it speaks (`oldest` to `version`), and the agent uses the newest that both know, or says which side is old. A new field does not change the number; a change that an old side would not notice does. This matters because a guest that comes back from a copy of its memory is the program of the day of the copy.

### Templates, ready sandboxes and copies outside

Built in [#424](https://github.com/D2LE2/norix/issues/424), [#425](https://github.com/D2LE2/norix/issues/425), [#427](https://github.com/D2LE2/norix/issues/427) and [#428](https://github.com/D2LE2/norix/issues/428).

- **A template is a sandbox that ran some commands and was copied.** In a micro-VM the copy has its memory. A version never changes, so what starts from `name@2` today and in a month is the same.
- **A pool is made of ordinary sandboxes** that nobody sees until somebody asks for one like them. Nobody ran anything in them, so there is nothing to forget. They leave their place when a person needs the memory.
- **A copy outside is one encrypted file**, with the disk of its image inside. That repeats the image in each copy: in exchange, a copy is complete, and deleting it cannot break another one. In the node, the image and the memory are shared.
- **A key for each copy, and not one for each organization**: a key that leaks opens one copy. AES-256-GCM in blocks, and the seal of each one has its number and if it is the last. That is also what point 3 called a signature: only who has the key can make a file that opens.
- **A memory goes only to a node with the same version of the hypervisor and the same processor.** Cloud Hypervisor permits one or two newer versions; the processor is what makes a restored kernel fail in ways that nobody understands, so Norix looks at both.

### Credentials without interception ([#435](https://github.com/D2LE2/norix/issues/435))

Point 4 allowed opening the TLS of some hosts, with a certificate of Norix that the sandbox trusts. **What was built does not do it.** The programs ask another address, `http://<host>.norix:4180`, that is the node, and the node asks the API with HTTPS and adds the key. The result is the same, the key is never inside, without a certificate authority on each node and without changing what each language trusts. A program that cannot change its address cannot use it: if somebody needs that, the interception can come later, for each host.

## Open questions

| Question | Where it is decided |
|---|---|
| Protocol of the channel, and proxies in front of the panel | Answered above, [#398](https://github.com/D2LE2/norix/issues/398) |
| Format of the snapshots, and how to not save the same twice | Answered above, [#427](https://github.com/D2LE2/norix/issues/427) |
| How many terminals and commands at once on each node | 8 terminals with a name in each sandbox and 128 in each node, with 128 KiB of output each ([#392](https://github.com/D2LE2/norix/issues/392)). For the rest, [#410](https://github.com/D2LE2/norix/issues/410) (v1.1.0) |
| Where the code of `norix-guest` is | Answered above: `guest/`, and inside the agent |

## References

- [ADR-009](./ADR-009-sandboxes-scope-and-releases.md) · [ADR-010](./ADR-010-sandbox-isolation-tiers.md) · [ADR-004](./ADR-004-agent-auth.md) (node trust) · [ADR-003](./ADR-003-build-secrets.md)
- Epic [#338](https://github.com/D2LE2/norix/issues/338)
- Code touchpoints (today): `control-plane/internal/api/sandbox.go`, `control-plane/internal/db/sandboxes.go`, `agent/src/microvm.rs`, `proto/v1/sandbox.proto`
