# Nodes & agents

Agents are processes on your machines that enroll with the control plane, heartbeat, and reconcile containers.

Desired state is delivered on the heartbeat **and** via a `WatchDesired` long-poll so deploys converge in ~ms–1s instead of waiting up to `NORIX_HEARTBEAT_SECS`. See [Faster reconcile](./faster-reconcile.md).

## Join a node

1. **Nodes** → **Create join token** (optional suggested name)
2. On the worker:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-rc.1/scripts/install-agent.sh \
  | bash -s -- --version v1.0.0-rc.1 \
      --control-plane 'https://YOUR_CP' \
      --token 'JOIN_TOKEN'
```

Labs without systemd: add `--supervise none`.

The installer checks **SHA256SUMS** and the **cosign** signature, and stops if either fails or cannot be downloaded. If the server has no `cosign`, it downloads a fixed version, checks its hash and removes it at the end. `--skip-cosign` is only for your own builds.

Installing again or updating keeps the settings that you added to `/var/lib/norix-agent/agent.env`.

If the host has no `/var/run/docker.sock` (and no containerd socket), `install-agent.sh` prints a **WARNING** and the agent logs the same — enroll still succeeds so you can add Docker later. Without a runtime this node will not receive builds/deploys.

When the socket **is** present, the agent mounts it — that is powerful (≈ host root on rootful Docker). Production Compose keeps the socket off the control plane; see [Docker socket](./docker-socket.md).

Node credentials: **Rotate token** / **Revoke token** and optional mTLS fingerprint — [Agent authentication](./agent-auth.md).

3. Confirm **online**, hostname, **Agent version**, **Docker = yes**

## Schedule controls

- **Cordon** — no new workloads
- **Drain** — moves its applications to other nodes and takes no new ones. Each old copy keeps running until the new one works, so an application is not interrupted; its address changes, because it has the IP and the port of the node. Without another node, nothing stops. Warns if workloads with [persistent volumes](./volumes.md) are on the node (data is node-local and not auto-moved: they keep running there)
- **Role / zone** — scheduling hints (`worker` / `edge`, zone labels)

## Update agents

Keep agent versions aligned with the control plane.

| Path | How |
|---|---|
| **UI** | Select node → **Update agent** (pins `desired_agent_version`; agent self-updates on heartbeat) |
| **CLI on the node** | `norix-agent update --version v1.0.0-rc.1` or `install-agent.sh --update --version …` |
| **Check** | `norix-agent check` (no join token required) |

Full detail: [`UPDATE_AND_UNINSTALL.md`](../UPDATE_AND_UNINSTALL.md).

## Uninstall agent

```bash
norix-agent uninstall [--purge]
# or scripts/uninstall-agent.sh
```

## When a node goes down

After about 45 seconds without an answer, the node is `offline` and its applications move to another node. Applications with [persistent volumes](./volumes.md) do not move: their data is on that node.

> After the panel starts, it waits 45 seconds before it decides that a node is down: the nodes need time to connect again.

The containers of a node that lost its connection can still run there. Norix remembers them, and when the node comes back:

1. It waits until the new copy runs. A copy that fails to start never costs you the old one.
2. It removes the old copy. The new one is not touched.

If you delete the application before the node comes back, it stays in the list as `deleting`, then `orphaned`, until the node confirms. See [stuck deletes](../runbooks/STUCK_DELETING.md).

Norix removes only the copies it moved itself. It never removes a container it does not know.

## Remove a worker from the fleet (#221)

Revoke alone leaves an **offline / revoked** row in Nodes. To clear it:

1. **Drain** the node (AlertDialog) — wait until its applications run on other nodes. Those with volumes are **not** moved: back them up, then stop them.
2. On the host: `norix-agent uninstall [--purge]` (optional but recommended).
3. Nodes → open the node → **Revoke token** (if still enrolled) → **Remove node** (owner/admin; AlertDialog).
4. The API returns `FailedPrecondition` if replicas/stacks are still assigned — finish drain/stop, then retry.
5. Members cannot remove nodes (owner/admin only). Audit event: `node.deleted`.

Re-enroll later with a fresh **Join token**.

The local control-plane node cannot be removed.
