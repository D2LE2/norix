# Brief for an external security review of the sandboxes

For a person or a company that has never worked on Norix (#476). **Nobody has done this review yet**: what the project has are reviews by an AI and its own tests. Read first the [threat model](../threat-model-sandboxes.md), which says who attacks, what stops them and what is accepted.

## What Norix is, in five lines

A control plane in Go (`control-plane/`, with PostgreSQL) and an agent in Rust (`agent/`) that runs as root on each server. A sandbox runs code that nobody trusts on one of those servers, next to the apps of its owner. It can be a container, a container with gVisor, or a micro-VM of Cloud Hypervisor with a small program of ours inside (`guest/`). The agent opens one WebSocket to the panel, and everything goes through it. [ADR-010](../adr/ADR-010-sandbox-isolation-tiers.md) and [ADR-011](../adr/ADR-011-sandbox-control-plane-guest-snapshots.md) have the reasons.

## The question

Can the code of a sandbox, or a person of another organization, do something on the server, in another sandbox, in the private network or in the panel that the threat model says that they cannot?

## In scope, with the most important first

| Part | Where to start | What worries us most |
|---|---|---|
| From the micro-VM to the node | `agent/src/vm.rs`, `guest/src/lib.rs` | The process of the hypervisor after an escape: its user, its files, its network. What the guest answers on vsock |
| Network of the sandboxes | `agent/src/sandbox_net.rs`, `sandbox_watch.rs` | To leave the list of addresses, to use the address of another one, DNS |
| Keys that the node adds | `agent/src/sandbox_broker.rs`, `control-plane/internal/db/sandbox_credentials.go` | One sandbox that uses or reads the key of another |
| Copies with memory, forks and templates | `agent/src/vm_copies.rs`, `guest/src/boot.rs` | Random numbers, identities or secrets that two sandboxes share |
| Copies outside of the node | `agent/src/sandbox_store.rs`, `control-plane/internal/db/sandbox_storage.go` | Who controls the S3 and changes or reads a copy. What a changed copy can do when a node opens it as root |
| Volumes | `agent/src/sandbox_volumes.rs` | A file system that a sandbox wrote and that the kernel of the node mounts, in the container kind |
| Channel between panel and agent, and between panels | `agent/src/sandbox_channel.rs`, `control-plane/internal/sandboxhub/`, `control-plane/internal/api/sandbox_peers.go` | A false message, or one that is repeated |
| Organizations | `control-plane/internal/api/sandbox*.go`, `control-plane/internal/db/sandbox*.go` | An id of another organization, a rule (`sandbox_policies.go`) that can be avoided |
| Ports and names | `control-plane/internal/api/sandbox_ports.go`, `agent/src/edge.rs` | The session of the panel, a name of somebody else, certificates |
| The part of E2B | `control-plane/internal/api/e2b.go` | A way in that has fewer checks than the rest of the API |

## Out of scope

- Apps, databases and builds: they are not for code that nobody trusts. Firecracker and Wasm are frozen and are not used by the sandboxes.
- New holes in Linux, KVM, Cloud Hypervisor, gVisor, Docker or PostgreSQL, and channels through the hardware. How Norix configures them is in scope.
- An administrator of the panel against their own servers: they can already run what they want there.
- To stop a real service. Use your own installation.

## What we give

- One commit, that does not change during the review. Its name goes in the report.
- An installation that you make yourself, with made-up data: a server with KVM, Ubuntu 24.04, 4 processors and 8 GB. [Install](../user/getting-started.md), then [add the server as a node](../user/sandboxes.md#start). You need two organizations, with an owner in each one.
- The tests that attack: `test/smoke/sandboxes.sh` with `RUN=TestLiveHostile`, and `cargo test` in `agent/` and `guest/`.
- A person who answers questions about the code.

## What we need

- Each finding with what is needed to do it, how to repeat it and how serious it is (critical, high, medium or low).
- Findings in private, with a [draft advisory](https://github.com/D2LE2/norix/security/advisories/new), never in an issue.
- What was looked at and nothing was found: it is as useful as a finding.
- A second look at the critical and high ones after they are corrected, and a summary that can be public.

## After it

Each finding has its own correction with a test that fails without it. A critical or high one stops the release. For a medium or low one that is not corrected, the reason is written in the threat model. The public summary is linked from [SECURITY.md](../../SECURITY.md).

## How to choose who does it

Somebody who did not write Norix, with public work on virtual machines or containers and on Go or Rust. Free programs for open source, such as [OSTIF](https://ostif.org/), are a way to ask. The decision, and any cost, is of the owner of the project.

## Before asking for it

| | |
|---|---|
| Threat model with every new part | Done |
| Attack tests in the three isolations, in CI | Done |
| Review by an AI that did not write the code, with its corrections | [#795](https://github.com/D2LE2/norix/issues/795) |
| A real server with KVM, not a machine of CI | Pending |
| Who does it, and when | Pending |
