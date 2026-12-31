# Norix agent

Rust node agent: enroll, heartbeat inventory, container reconcile, git builds, edge (Caddy), mesh (WireGuard/nft/DNS), Wasm staging, and micro-VM boot intents.

## Build

```bash
cargo build --release
```

Binary: `target/release/norix-agent`

## Run

```bash
cp .env.example .env   # if present
export NORIX_JOIN_TOKEN=...   # from dashboard Nodes → join token
export NORIX_CONTROL_PLANE_URL=http://127.0.0.1:8080
./target/release/norix-agent
# or: cargo run --release
```

Requires `docker` or `nerdctl` on PATH for container Deploy/Build. Without a runtime the agent still heartbeats (degraded).

### Environment variables

Core settings (read in `agent/src/config.rs` unless noted):

| Variable | Default | Purpose |
|----------|---------|---------|
| `NORIX_CONTROL_PLANE_URL` | `http://127.0.0.1:8080` | Control plane base URL. |
| `NORIX_JOIN_TOKEN` | — | One-time join token from **Regions & nodes**; only needed until the node is enrolled. |
| `NORIX_NODE_NAME` | host name (`norix-node` if unknown) | Name the node registers with. |
| `NORIX_AGENT_WORKDIR` | `./.agent` (`/var/lib/norix-agent` when installed by `install-agent.sh`) | State directory (`node-state.json`, logs). |
| `NORIX_HEARTBEAT_SECS` | `10` | Heartbeat interval in seconds (must be at least 1). |
| `NORIX_WATCH_DESIRED` | on | Long-poll `WatchDesired` for faster reconcile (#44); set `0`/`false`/`off`/`no` for heartbeat-only. |
| `NORIX_WATCH_TIMEOUT_SECS` | `25` (max `30`) | Long-poll timeout. |
| `NORIX_AGENT_LOG_LEVEL` | `info` | `tracing` filter. |
| `NORIX_GIT_SSRF_ALLOWLIST` | empty | Comma-separated hostnames or CIDRs that Git clone URLs may resolve to even if private (`agent/src/gitssrf.rs`). |
| `NORIX_BUILD_CONCURRENCY` | `2` (1–8) | Builds that may run at once on this node; extra builds report `queued` (`agent/src/build.rs`). |
| `NORIX_BUILD_TIMEOUT_SECS` | `3600` (60–21600) | Wall-clock limit for one build. |
| `NORIX_BUILDKIT_CPUS` / `NORIX_BUILDKIT_MEMORY` | unset | Optional limits for the shared BuildKit container (for example `2` and `4g`). |
| `NORIX_COMPOSE_BIND_ALLOWLIST` | empty | Extra host paths that Compose bind mounts may use outside the checkout (#147). |
| `NORIX_COMPOSE_UP_TIMEOUT_SECS` | `3600` (60–21600) | Timeout for `docker compose up`. |
| `NORIX_WASM_SERVE` | on | Set `0`/`false`/`off`/`no` to skip `wasmtime serve` (#47). |
| `NORIX_NODE_HOST_SHELL` | off | Set `1`/`true`/`yes`/`on` to allow the web shell on the node host (`agent/src/shell.rs`, ADR-006). |
| `NORIX_MANAGED_DB_BIND` | `127.0.0.1` | IP address where new managed databases listen. `0.0.0.0` opens them to every network: Docker ports bypass `ufw`. |
| `NORIX_EDGE_STATE_DIR` | `NORIX_AGENT_WORKDIR/edge` | Where the edge (Caddy) state file is kept. |
| `NORIX_CADDY_ADMIN_LISTEN` | what Caddy already uses | Address of Caddy's admin API, sent with every edge change. It has no authentication: keep it on loopback or a private Docker network. |
| `NORIX_AGENT_CLIENT_CERT` / `NORIX_AGENT_CLIENT_KEY` | unset | Optional mTLS client identity, both required (#13; `agent/src/client.rs`). |
| `NORIX_AGENT_CA_CERT` | unset | Optional PEM CA bundle used to trust the control plane. |

Micro-VM settings (Experimental):

| Variable | Purpose |
|----------|---------|
| `NORIX_MICROVM_KERNEL` | Kernel of the guests (default: the one of `scripts/microvm/fetch.sh`, in `/opt/norix/microvm`) |
| `NORIX_MICROVM_ROOTFS` | Optional shared rootfs; if unset, agent converts workload OCI → ext4 |
| `NORIX_MICROVM_ROOTFS_SIZE_MB` | Size for generated ext4 (default `512`) |
| `NORIX_MICROVM_GUEST_IP` / `GUEST_PORT` | DNAT target when publishing `host_port` (default `192.168.249.2:80`) |
| `NORIX_MICROVM_HYPERVISOR` | `cloud-hypervisor` (default), `firecracker`, or `auto`: Cloud Hypervisor, and Firecracker only when it is the only one installed (#723) |
| `NORIX_FIRECRACKER` | Firecracker binary (default `firecracker`) |
| `NORIX_FIRECRACKER_JAILER` | Set `1` to launch via `jailer` |
| `NORIX_CLOUD_HYPERVISOR` | Cloud Hypervisor binary (default: the one of `scripts/microvm/fetch.sh`, or the one in the `PATH`) |

> **Note:** `NORIX_APPLY_WIREGUARD` is a **control-plane** setting, not an agent one. It defaults to on (apply); set `0`/`false`/`dry-run` on the control plane to write mesh configs only. Agents still skip the live apply if `wg-quick` or `nft` is missing, and failures roll back (#48). See [`docs/user/network.md`](../docs/user/network.md).

## What it reconciles

1. **Containers / static-site / compose images** — pull/run/rm with labels `norix.*`, `--memory`, `--cpu-shares`
2. **Git builds** — clone → Dockerfile/compose → tag → `ReportBuild`
3. **Edge** — Caddy admin `/load` + rollback
4. **Mesh** — write `wg-norix.conf`, `norix.nft`, `dns-hosts`, certs; apply when `plan.apply`
5. **Wasm** — `DesiredWasmPlan` → OCI/HTTP materialize → Wasmtime fuel/mem + default `serve` → edge listen_port → `ReportWasm` (#47; opt-out `NORIX_WASM_SERVE=0`)
6. **Micro-VM** — KVM check; OCI→ext4; Cloud Hypervisor **or** Firecracker + TAP/logs (#46/#51)

Every heartbeat carries a versioned inventory of the containers labeled `norix.workload_id`. On start-up the agent applies nothing until the control plane accepts the first one, so a restart adopts running containers ([runbook](../docs/runbooks/AGENT_CP_RESTART_ADOPT.md)).

## Installer

Run the installer from the **repository root**, not from `agent/`. The script path below is relative to the root, and `--from-source` builds `agent/` from that checkout:

```bash
./scripts/install-agent.sh --control-plane http://127.0.0.1:8080 --token "$JOIN_TOKEN" --from-source
```

## Subcommands

| Command | What it does |
|---------|--------------|
| `norix-agent` | Runs the agent (enroll on first start, then heartbeat and reconcile). |
| `norix-agent check` (or `--check`) | Validates the configuration, probes `GET /healthz` on the control plane and detects the container runtime, then exits. It needs no join token. |
| `norix-agent update --version TAG` | Self-updates to the given release tag (for example `v1.0.0-rc.1`). Without `--version`, it uses `NORIX_VERSION` or `NORIX_AGENT_VERSION`. |
| `norix-agent uninstall [--purge]` | Runs `scripts/uninstall-agent.sh` (the local copy when run from a checkout, otherwise the one from GitHub) to remove the binary and service. `--purge` also deletes the state directory. |

## Honest v1 limits

- Wasm (experimental) stages real `.wasm` and serves when wasmtime is installed; OCI images must contain a `.wasm` blob.
- Micro-VM is **Experimental** (#46; open work in #340 / #342): needs KVM; hypervisor and kernel with `scripts/microvm/fetch.sh`; rootfs via OCI conversion or `NORIX_MICROVM_ROOTFS`. See `docs/user/microvm-isolation.md`.
- Mesh apply defaults on; opt out with `NORIX_APPLY_WIREGUARD=0` (see `docs/user/network.md`, #48).
