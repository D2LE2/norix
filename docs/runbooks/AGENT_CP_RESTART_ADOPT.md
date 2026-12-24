# Agent / control-plane restart: adoption and acks (#315)

**Español:** [`AGENT_CP_RESTART_ADOPT.es.md`](./AGENT_CP_RESTART_ADOPT.es.md)

Restarting the agent or the control plane does not restart the workloads. Both sides rebuild their view from the containers that already run, then reconcile.

## Identity

| Container label | Meaning |
|---|---|
| `norix.workload_id` | Parent workload. Before #315 it held the replica id. |
| `norix.replica_id` | `workload_replicas.id`. Reconcile identity. |
| `norix.spec_hash` | Hash of the effective `run` arguments: image, env, ports, limits, network, mounts. |
| `norix.generation` | `desired_generation` it was created for. Compared by equality, never by order. |

Containers created before #315 have no `replica_id` / `spec_hash`. They are adopted with the old rule (same generation and image), so upgrading the agent does not recreate them.

## Agent start-up

1. Scan `docker ps -a --filter label=norix.workload_id`.
2. Send the first heartbeat with the inventory, a random `boot_id` and `sequence=1`.
3. Apply desired state, only after the control plane accepted step 2.

If the scan fails or the control plane is down, the agent retries with backoff and jitter (1 s to 30 s) and does not touch any container. After boot it scans again on every cycle. A failed scan means *unknown*: that cycle changes nothing.

## What the agent decides

| Desired | Container | Decision |
|---|---|---|
| run | none | Run |
| run | running, same spec | Noop |
| run | running, same spec, **new generation** (Deploy / Restart button) | Replace (rolling or recreate) |
| run | running, other spec | Replace |
| run | stopped, same spec | **Start**, same container id |
| run | stopped, other spec | Recreate |
| keep (`none`) | running, same image | Noop. Edited variables wait for the next deploy. |
| keep (`none`) | stopped, same image | Start |
| keep (`none`) | crash loop | Report `failed`, remove |
| stop | any | Stop and keep the container |
| delete / drain | any | Stop, remove, verify with `inspect` |

`Run` is never chosen when a container of the replica exists. With several containers for one replica, the agent uses the most recent running one, reports the others in the workload error, and creates none.

## What the control plane adopts

An accepted inventory updates observed columns of `workload_replicas` (`container_id`, and `status` back to `running` when the container of the current generation is up). It never changes `desired_generation` or `desired_action`.

An inventory is dropped, with a `obsolete node inventory ignored` warning, when its `sequence` is not newer for the same `boot_id`, or its `boot_id` was already replaced by another agent process.

## Ack contract (used by #293)

| Ack | Sent when | Report |
|---|---|---|
| `stopped` | No container of the replica is running | `status=stopped`, `container_id` of the kept container |
| `deleted` | `inspect` says the container does not exist | `status=stopped`, empty `container_id` |

- Every ack carries the replica id and the `observed_generation` it served. The control plane compares it by equality, so the ack of an earlier Stop cannot complete a later Delete.
- If the engine refuses to stop or remove, the agent reports `running` with a message, and the request stays pending.
- The row is purged only after the ack of the current generation.
- **Pending in #293:** a node that never answers. The agreed behaviour is a timeout that ends in a visible `orphaned` state for the operator to resolve. Today the workload stays in `deleting`.

## Check it

```bash
test/smoke/restart-adopt.sh          # 20 random restarts against real Docker
N=50 SEED=7 test/smoke/restart-adopt.sh
```

By hand:

```bash
docker ps --no-trunc --filter label=norix.replica_id --format '{{.ID}} {{.Names}} {{.Status}}'
sudo systemctl restart norix-agent    # or restart the control plane
# Same ID afterwards. In the agent log: "boot inventory accepted", no "running new container".
```

## Limits

- `docker rm` or a Recreate loses the writable layer. Named volumes (`norix-wv-…`) survive. See [volumes](../user/volumes.md).
- Containers of workloads deleted while the node was offline are not cleaned up yet.
- The embedded runtime (`NORIX_EMBEDDED_RUNTIME=1`) keeps its previous behaviour: Stop removes the container.
