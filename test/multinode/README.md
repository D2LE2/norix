# Multi-node E2E smoke (#37)

Pragmatic CI stack: **Postgres + control plane + 3 agents** on one Docker host.

## Limitation

All agents mount the **same host `docker.sock`**. This proves enroll, heartbeats, cordon/drain, and offline-after-kill. It proves placement and moves between agents, and the private network between agents (WireGuard, or `wireguard-go` when the machine has no module), but **not** the firewalls between real machines or per-node Docker isolation (that would need DinD / VMs).

The agent image is `debian:trixie-slim` so host-built binaries (ubuntu-latest / Debian 13, glibc ≥ 2.39) can run inside the container.

**Ports:** the lab CP publishes on host **18080**. Workload host ports are allocated in **20000–28999** (Wasm uses 19000–19999). The smoke only removes the containers that it creates.

## Quick start

```bash
# From repo root (builds binaries on first run)
./test/multinode/smoke.sh
```

Optional:

| Env | Effect |
|---|---|
| `NORIX_MN_KEEP=1` | Leave compose up after the smoke |
| `NORIX_CP_URL` | Override API base (default `http://127.0.0.1:18080`) |

## What the smoke asserts

1. `/healthz` on the control plane  
2. First-admin bootstrap (or login) via Connect JSON `POST /api/v1.AuthService/…` (`test/lib/rpc.sh`)  
3. Three join tokens → three agents → **3 online** nodes  
4. Every agent reaches the others through WireGuard, without starting it again at each check-in, and again after a key rotation (#348)  
5. Project + workload with `replicaCount=2`  
6. Deploy → two replicas with a container on **two different agents**  
7. Cordon + drain on one node  
8. `docker kill` one agent → status **offline** within ~2 min; ≥2 nodes remain online  
9. Both replicas end on the agent that is left  
10. Tear down  

When it fails: [`MULTINODE_E2E_FAILURES.md`](../../docs/runbooks/MULTINODE_E2E_FAILURES.md)

## Compose only

```bash
cd test/multinode
cp .env.example .env   # fill NORIX_BUILD_SECRETS_KEY + binary paths
# After bootstrap + join tokens in .env:
docker compose --env-file .env up -d --build
```
