# Network & edge

## Internet access of an app

On **Networks**, select **Change** next to an app and choose what it can reach:

| Option | What the app can reach |
|---|---|
| **All the internet** | Everything. The usual choice |
| **Nothing** | Only the apps and databases of its project |
| **Only some addresses** | Its project and the IP addresses or ranges that you write. DNS too |

A limited app still receives visits. The change takes a few seconds and the app does not restart.

**State** says what the node confirms: **Limited** means that the rules are on. **Not limited** says why.

- The node needs the `nftables` package and an agent that runs as root, as the installer sets it. `NORIX_APPLY_WIREGUARD` does not change this.
- Write IP addresses, not names: a name like `api.example.com` changes its address.
- The limit is for what leaves the project. The app still reaches the server where it runs, and it may still look up names.
- After the server restarts, the limit comes back when the agent starts. Apps may start some seconds before.
- In a project with a limited app, a new container gets internet when the agent sees it, in about 5 seconds.
- It works for apps in containers. Apps with Compose, micro-VMs and functions cannot be limited.
- With Compose or a database in the same project, a limited app can use them to reach the internet if they allow it.

## Private network (WireGuard) (#48)

> **Beta.** CI does not test the connection between real servers yet ([#348](https://github.com/D2LE2/norix/issues/348)).

Private network `10.88.0.0/16` with FQDN `*.norix.internal`. The panel includes a DesiredNetworkPlan on check-ins.

| Mode | How |
|---|---|
| **Apply on (default)** | `NORIX_APPLY_WIREGUARD` unset / `1` / `true` — agents run `wg-quick` when `wg-quick` and `nft` exist |
| **Dry-run** | `NORIX_APPLY_WIREGUARD=0` (or `false` / `off` / `dry-run`) — write `wg-norix.conf` / `norix.nft` / DNS snapshot only |
| **Unsupported host** | Without `wg-quick` or `nft` the node is not connected, and **Networks** says so |

On apply failure the agent **rolls back** to the previous WireGuard (and nft) config when a prior copy exists.

### Key rotation

`AgentService.RotateNodeWireGuardKeys` (owner/admin session) replaces one node's keypair, keeps the address in the private network, audits `node.wg_rotate`, and bumps `network_generation` for the whole org so peers refresh.

### Connectivity contract

App DNS (`ServiceFQDN`) points at peer addresses in the private network that appear in WireGuard `AllowedIPs`. Unit test: `go test ./internal/network/ -run Connectivity -count=1`. Lab smoke: `./test/mesh/connectivity.sh`.

## Networks page

With two or more nodes, **Networks** shows the private address of each one, its state and the last error. The projects of a node are separated by Docker: each one has its own network.

## Edge

Edge routing (Caddy) terminates TLS and forwards to app upstreams. Agents may apply edge plans when acting as edge nodes.

If HTTPS links look wrong, check `NORIX_EDGE_HTTPS_PORT` (default `443`) and your reverse proxy mapping.
