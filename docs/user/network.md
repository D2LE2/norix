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
- In a project with a limited app, a new container gets internet when the agent sees it: at once with Docker, and in about 5 seconds with other engines. When a container stops, its permission is not for the next one that gets its address.
- It works for apps in containers. Apps with Compose, micro-VMs and functions cannot be limited.
- With Compose or a database in the same project, a limited app can use them to reach the internet if they allow it.

## Private network (WireGuard) (#48)

> **Beta.** CI connects three agents through WireGuard, changes a key and connects them again (#348). They run on one machine: servers of different providers are not tested yet ([#595](https://github.com/D2LE2/norix/issues/595)).

Each node needs `wireguard-tools` and `nftables`, and the **UDP port 51820** open for the other nodes. They look for each other at the IP that the panel sees for each node, so their names do not need DNS. If the panel cannot see it (its own server), that node connects to the others by itself.

Private network `10.88.0.0/16` with FQDN `*.norix.internal`. The panel includes a DesiredNetworkPlan on check-ins.

| Mode | How |
|---|---|
| **Apply on (default)** | `NORIX_APPLY_WIREGUARD` unset / `1` / `true` — agents run `wg-quick` when `wg-quick` and `nft` exist |
| **Dry-run** | `NORIX_APPLY_WIREGUARD=0` (or `false` / `off` / `dry-run`) — write `wg-norix.conf` / `norix.nft` / DNS snapshot only |
| **Unsupported host** | Without `wg-quick` or `nft` the node is not connected, and **Networks** says so |

The agent keeps the configuration in its own directory, and copies it to `/etc/wireguard/wg-norix.conf` to start it: since 26.04, Ubuntu lets `wg-quick` read only that directory.

The agent starts WireGuard again only when the plan changes. On apply failure the agent **rolls back** to the previous WireGuard (and nft) config when a prior copy exists.

### Key rotation

`AgentService.RotateNodeWireGuardKeys` (owner/admin session) replaces one node's keypair, keeps the address in the private network, audits `node.wg_rotate`, and bumps `network_generation` for the whole org so peers refresh.

### Connectivity contract

App DNS (`ServiceFQDN`) points at peer addresses in the private network that appear in WireGuard `AllowedIPs`. Unit test: `go test ./internal/network/ -run Connectivity -count=1`. Real connection, with three agents: `./test/multinode/smoke.sh`.

## Networks page

With two or more nodes, **Networks** shows the private address of each one, its state and the last error. The projects of a node are separated by Docker: each one has its own network.

## Edge

Edge routing (Caddy) terminates TLS and forwards to app upstreams. Agents may apply edge plans when acting as edge nodes.

If HTTPS links look wrong, check `NORIX_EDGE_HTTPS_PORT` (default `443`) and your reverse proxy mapping.
