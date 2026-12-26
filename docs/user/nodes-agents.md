# Nodes & agents

Agents are processes on your machines that register with the panel, tell it that they are alive, and keep the containers as they should be.

Desired state arrives with its periodic check-in **and** via a `WatchDesired` long-poll so deploys converge in ~ms–1s instead of waiting up to `NORIX_HEARTBEAT_SECS`. See [Faster reconcile](./faster-reconcile.md).

## Join a node

1. **Nodes** → **Connect a node**. The page has the command, with a key that works once, for one hour.
2. Enter your server as root and paste it:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-rc.1/scripts/install-agent.sh \
  | bash -s -- --version v1.0.0-rc.1 \
      --control-plane 'https://YOUR_CP' \
      --token 'JOIN_TOKEN'
```

Labs without systemd: add `--supervise none`.

The installer checks **SHA256SUMS** and the **cosign** signature, and stops if either fails or cannot be downloaded. If the server has no `cosign`, it downloads a fixed version, checks its hash and removes it at the end. `--skip-cosign` is only for your own builds.

Installing again or updating keeps the settings that you added to `/var/lib/norix-agent/agent.env`.

If the host has no `/var/run/docker.sock` (and no containerd socket), `install-agent.sh` prints a **WARNING** and the agent logs the same — adding the node still succeeds so you can add Docker later. Without a runtime this node will not receive builds/deploys.

When the socket **is** present, the agent mounts it — that is powerful (≈ host root on rootful Docker). Production Compose keeps the socket off the panel; see [Docker socket](./docker-socket.md).

3. The page waits and says when the server is connected, and whether it can run apps.

To give the node a name, or to use another address of the panel, open **More options**. Its key and its certificate are in the node → **Settings** → **More options** ([Agent authentication](./agent-auth.md)).

## The page of a node

It says what the node runs and, for each thing, whether it moves or stays when you empty the node. If the node does not answer, it says what to check.

- **Pause** — no new apps
- **Empty** — moves its apps to other nodes and takes no new ones. Each old copy keeps running until the new one works, so an app is not interrupted; its address changes, because it has the IP and the port of the node. Without another node, nothing stops. Apps with [persistent volumes](./volumes.md), apps with Compose and databases stay, because their data is on the node. Norix names them before you confirm
- **Use again** — it takes apps again
- **Zone** (in **Settings**) — an app that asks for this zone goes to this node first

## Update agents

Keep agent versions aligned with the panel.

| Path | How |
|---|---|
| **Panel** | The page of the node says when it has another version than the panel → **Update**. The agent updates itself in a few seconds |
| **CLI on the node** | `norix-agent update --version v1.0.0-rc.1` or `install-agent.sh --update --version …` |
| **Check** | `norix-agent check` (no key to add a node required) |

Full detail: [`UPDATE_AND_UNINSTALL.md`](../UPDATE_AND_UNINSTALL.md).

## Uninstall agent

```bash
norix-agent uninstall [--purge]
# or scripts/uninstall-agent.sh
```

## When a node goes down

After about 45 seconds without an answer, the node is **not connected** and its apps move to another node. Apps with [persistent volumes](./volumes.md) do not move: their data is on that node.

> After the panel starts, it waits 45 seconds before it decides that a node is down: the nodes need time to connect again.

The containers of a node that lost its connection can still run there. Norix remembers them, and when the node comes back:

1. It waits until the new copy runs. A copy that fails to start never costs you the old one.
2. It removes the old copy. The new one is not touched.

If you delete the app before the node comes back, it stays in the list as `deleting`, then `orphaned`, until the node confirms. See [stuck deletes](../runbooks/STUCK_DELETING.md).

Norix removes only the copies it moved itself. It never removes a container it does not know.

## Remove a worker from Norix (#221)

Revoke alone leaves a **not connected / revoked** row in Nodes. To clear it:

1. **Empty** the node and wait until its page says that it is empty. What has its data there does **not** move: back it up, then delete it.
2. On the host: `norix-agent uninstall [--purge]` (optional but recommended).
3. Open the node → **Settings** → **Remove node** (owner or admin).
4. While the node still has an app, a Compose app or a database, Norix does not remove it, and the message names them (`FailedPrecondition` in the API).
   From a terminal: `norix nodes drain <node>`, and then `norix nodes delete <node> --yes` ([CLI](./cli.md)).
5. Members cannot remove nodes (owner/admin only). Audit event: `node.deleted`.

Add it again later with a fresh **key to add a node**.

The local panel node cannot be removed.
