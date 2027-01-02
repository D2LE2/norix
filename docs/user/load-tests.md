# Load tests (k6)

Norix ships Grafana [k6](https://grafana.com/docs/k6/latest/) scripts under [`test/load/`](../../test/load/). They exercise the **Connect JSON** HTTP API that the dashboard and CLI already use (`POST /api/v1.Service/Method` with `Content-Type: application/json` and `Connect-Protocol-Version: 1`).

## Scripts

| Script | What it hits | When to run |
|---|---|---|
| [`k6-smoke.js`](../../test/load/k6-smoke.js) | `GET /healthz` only | CI smoke or quick local check |
| [`k6-api.js`](../../test/load/k6-api.js) | Bootstrap/login, `CreateProject`, `CreateWorkload` + best-effort `Deploy`, `ListProjects`, concurrent health + list (check-in fan-out) | Lab with a real panel (`NORIX_LOAD_FULL=1`) |

### Check-in fan-out (simulated agents)

`AgentService/Heartbeat` requires a **node token** after `EnrollNode`. The load script does **not** register hundreds of fake agents (that would pollute inventory and need key to add a node). For simulated nodes, see [100 apps and 32 nodes](#100-apps-and-32-nodes). Here, the `heartbeat_fanout` scenario runs many concurrent:

1. `GET /healthz` — same cheap liveness path agents and probes use
2. Authenticated `ListProjects` — same Connect read path the UI and agents’ panel chatter amplify under many nodes

To exercise real check-ins once, register one agent and watch CP metrics while scaling that agent’s check-in interval — see [nodes-agents.md](./nodes-agents.md).

## Install k6

```bash
# Debian/Ubuntu example — or https://grafana.com/docs/k6/latest/set-up/install-k6/
sudo gpg -k
sudo gpg --no-default-keyring --keyring /usr/share/keyrings/k6-archive-keyring.gpg \
  --keyserver hkp://keyserver.ubuntu.com:80 --recv-keys C5AD17C747E3415A3642D57D77C6C491D6AC1D69
echo "deb [signed-by=/usr/share/keyrings/k6-archive-keyring.gpg] https://dl.k6.io/deb stable main" \
  | sudo tee /etc/apt/sources.list.d/k6.list
sudo apt-get update && sudo apt-get install k6
```

## Smoke (no full stack)

CI uses a tiny mock (`test/load/mock-healthz.py`) so the smoke job does not need Postgres or the panel:

```bash
python3 test/load/mock-healthz.py &   # listens on :8080
k6 run -e NORIX_API=http://127.0.0.1:8080 test/load/k6-smoke.js
```

Against a real CP:

```bash
curl -sf http://127.0.0.1:8080/healthz   # expect ok
k6 run -e NORIX_API=http://127.0.0.1:8080 test/load/k6-smoke.js
```

## Full API scenario (manual / lab)

Preconditions: Postgres + panel on `:8080` (see [CONTRIBUTING](../../CONTRIBUTING.md)). Prefer a **fresh** org for bootstrap, or pass existing credentials.

```bash
export NORIX_API=http://127.0.0.1:8080
export NORIX_LOAD_FULL=1
# First-time DB (not yet bootstrapped):
export NORIX_LOAD_EMAIL="load-$(date +%s)@example.com"
export NORIX_LOAD_PASSWORD='load-test-password-change-me'
# Or already configured:
# export NORIX_LOAD_EXISTING_EMAIL=owner@example.com
# export NORIX_LOAD_EXISTING_PASSWORD='…'
# export NORIX_LOAD_TOKEN=…   # optional session bypass

k6 run test/load/k6-api.js
```

Useful knobs (all optional):

| Env | Default | Meaning |
|---|---|---|
| `NORIX_LOAD_DURATION` | `30s` | Scenario duration |
| `NORIX_LOAD_HEALTH_VUS` | `10` | Health scenario VUs |
| `NORIX_LOAD_READ_VUS` | `5` | ListProjects VUs |
| `NORIX_LOAD_DEPLOY_RATE` | `2` | CreateWorkload arrivals / s |
| `NORIX_LOAD_HB_VUS` | `25` | Fan-out ramp target |

`Deploy` without a connected agent often returns a Connect error (HTTP 4xx/5xx). The script treats that as acceptable — the goal is API pressure, not a green deploy.

## CI

GitHub Actions job **k6 health smoke** (see `.github/workflows/ci.yml`):

1. Installs k6
2. Starts `mock-healthz.py`
3. Runs `k6-smoke.js`

The full `k6-api.js` run is **manual** (needs DB + auth state). Do not enable it on every PR without a dedicated load environment.

## 100 apps and 32 nodes

`internal/loadtest` starts a real panel and PostgreSQL, 32 simulated nodes that send what an agent sends, 100 apps in one project and 8 open tabs of the panel. It measures the pages, and then restarts the panel with every node connected. It needs Docker and Go, and removes only what it created.

```bash
cd control-plane
go run ./internal/loadtest                       # ten minutes
go run ./internal/loadtest -duration 1h -check   # an hour; it fails if an objective is not met
```

The objectives: the panel and PostgreSQL, with one agent, under 500 MiB; p95 of the pages under 200 ms; no errors; every node back in less than a minute after a restart of the panel, and no app restarted. CI runs three minutes on each pull request, and accepts three times the objective in time because its machines are shared.

The nodes are simulated: they start no containers. Results: [Resource footprint](./footprint.md#100-apps-and-32-nodes).

## Measured results

On 2026-12-25, against a real panel and PostgreSQL on the same machine as k6: AMD A9-9410 (2 cores, 2016), 7.2 GiB of memory, Debian 13, k6 1.4. Default settings.

| Measure | `k6-smoke.js` | `k6-api.js` |
|---|---:|---:|
| Requests | 150 | 18,059 (426 per second) |
| Response time, median | 1.2 ms | 2.4 ms |
| Response time, p95 | 4.4 ms | 13.2 ms |
| `ListProjects`, p95 | — | 19 ms |
| Failed checks | 0 | 2 of 18,548 |

The 2 failed checks are one app that was not created: the script creates and deploys, 120 changes in 30 seconds, and Norix accepts 120 changes per minute from one session. The panel used 39 MiB of memory at the end.

## Sandboxes

`test/load/sandboxes.py` creates sandboxes on a node, runs commands and moves files through the panel, as the SDKs do. On 2026-12-29, with the panel, PostgreSQL, the agent and the client on the same machine: 4 processors of an Intel Xeon at 2.30 GHz, 16 GB of memory, gVisor 20261229.0, 20 sandboxes.

| Measure | Result |
|---|---:|
| Create one, with its image already there, median and p95 | 393 and 712 ms |
| A command, one after another, median and p95 | 17 and 19 ms |
| A command, 20 at the same time, median and p95 | 136 and 218 ms |
| Commands in a second | 139 |
| Write and read a file of 200 MiB | 257 and 310 MiB/s |
| Memory of the panel: before, with 20 sandboxes, with 100 commands open | 33, 36 and 43 MiB |
| Memory of the agent, in the same moments | 6, 6 and 10 MiB |
| Memory of a sandbox in gVisor that does nothing | about 25 MiB |

Between two real servers, the time of the network is added to each command, and the files go at the speed of the slower one.

### Many at once in micro-VMs

Each change makes 50 sandboxes from a template on one node with 4 processors and 16 GB, with 10 clients at the same time, and runs a command in each one. Two kinds of virtual machine of GitHub, on 2027-01-02:

| Measure | In Azure, once | In Amazon, 7 times in 6 machines |
|---|---:|---:|
| To make the 50 | 8.3 s | 5.9 to 6.6 s |
| A command in each of the 50 | 0.5 s | 0.4 to 0.5 s |
| Memory of each one, that does nothing | 5 MiB | 6 MiB |
| To start one alone, from zero, half of the times | 329 ms | 296 to 328 ms |
| The same, from a template | 227 ms | 153 to 175 ms |

Before the templates and the ones that are ready, every start was from zero. Before 2027-01-02, a micro-VM that did nothing woke up the server all the time (#834), and the same 6 machines of Amazon took between 9 and 92 s to make the 50. These micro-VMs are inside of another virtual machine. In the ones of Amazon, Norix leaves each micro-VM in the same processor, because one that moves can end (#802). No real server was measured yet.

## Related

- Playwright E2E: [`web/e2e/`](../../web/e2e/) · [web/README.md](../../web/README.md)
- API surface: Connect services under `/api/v1.*`
- Ops mindset: [SRE workbook — load testing](https://sre.google/workbook/table-of-contents/)
