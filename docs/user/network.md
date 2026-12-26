# Network & edge

## Private network (WireGuard) (#48)

> **Beta.** CI does not test the connection between real servers yet ([#348](https://github.com/D2LE2/norix/issues/348)).

Private network `10.88.0.0/16` with FQDN `*.norix.internal`. The panel includes a DesiredNetworkPlan on check-ins.

| Mode | How |
|---|---|
| **Apply on (default)** | `NORIX_APPLY_WIREGUARD` unset / `1` / `true` — agents run `wg-quick` + `nft` when those tools exist |
| **Dry-run** | `NORIX_APPLY_WIREGUARD=0` (or `false` / `off` / `dry-run`) — write `wg-norix.conf` / `norix.nft` / DNS snapshot only |
| **Unsupported host** | If `wg-quick` or `nft` is missing, apply is skipped safely (configs still written) |

On apply failure the agent **rolls back** to the previous WireGuard (and nft) config when a prior copy exists.

### Key rotation

`AgentService.RotateNodeWireGuardKeys` (owner/admin session) replaces one node's keypair, keeps the address in the private network, audits `node.wg_rotate`, and bumps `network_generation` for the whole org so peers refresh.

### Connectivity contract

App DNS (`ServiceFQDN`) points at peer addresses in the private network that appear in WireGuard `AllowedIPs`. Unit test: `go test ./internal/network/ -run Connectivity -count=1`. Lab smoke: `./test/mesh/connectivity.sh`.

## Networks page

Dashboard **Network** shows the state of the private network (`GetNetworkStatus`), including `apply_enabled`.

## Edge

Edge routing (Caddy) terminates TLS and forwards to app upstreams. Agents may apply edge plans when acting as edge nodes.

If HTTPS links look wrong, check `NORIX_EDGE_HTTPS_PORT` (default `443`; `VITE_EDGE_HTTPS_PORT` in local Vite) and your reverse proxy mapping.
