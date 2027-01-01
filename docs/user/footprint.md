# Resource footprint

How much memory, processor and disk Norix needs, measured on a real machine (#43, #542). The goal is that the panel, the agent and PostgreSQL together stay **under 500 MiB**, so that Norix fits in a small VPS and leaves the rest for your apps.

## Measured results

| Measure | No apps | 10 apps |
|---|---:|---:|
| Panel, memory | 36.5 MiB | 40.1 MiB |
| Agent, memory | 9.0 MiB | 10.0 MiB |
| PostgreSQL, memory | 48.2 MiB | 73.8 MiB |
| **All of Norix, memory** | **93.7 MiB** | **123.9 MiB** |
| Panel, processor | 0.5 % of a core | 0.9 % of a core |
| Agent, processor | 0.0 % of a core | 0.3 % of a core |

| Measure | Result |
|---|---:|
| Panel binary (includes the web panel) | 37.9 MiB |
| Agent binary | 8.5 MiB |
| From deploy to the first HTTP 200, median of 10 | 2.7 s |
| API, list 10 apps, p50 / p95 | 2.3 / 2.9 ms |
| Failed requests to an app while Norix is killed 6 times | 0 of 886 |

Machine: a CI runner of GitHub with an AMD EPYC 7763 (4 cores, virtual), 15.6 GiB of memory, Docker 29.4, on 2027-01-01, with everything of 1.0.0, also the micro-VMs, and no sandbox running. Before the sandboxes and the functions for teams, on 2026-12-25 and on an AMD A9-9410 of 2016 with 2 cores, Norix used 96.7 MiB with 10 apps, and a deploy took 3.6 s.

The memory of your apps, of the Caddy proxy and of the builds is not included. A build can use much more than Norix: see [Scale limits](./scale-limits.md).

## 100 apps and 32 nodes

The [scale limits](./scale-limits.md) that Norix supports, with simulated nodes (#679):

| Measure | 10 minutes | An hour |
|---|---:|---:|
| Panel, memory at most | 63.8 MiB | 65.6 MiB |
| PostgreSQL, memory at most | 240.5 MiB | 254.6 MiB |
| Memory of the panel, last third against the first | +2.4 % | +0.3 % |
| Panel, processor | 17.3 % of a core | 17.0 % of a core |
| PostgreSQL, processor | 27.9 % of a core | 27.9 % of a core |
| Connections to PostgreSQL, at most | 19 | 20 |
| Home, p50 / p95 / p99 | 6.6 / 10.3 / 13.7 ms | 6.5 / 9.8 / 12.3 ms |
| Projects | 2.8 / 4.5 / 7.0 ms | 2.6 / 3.8 / 5.8 ms |
| A project with its 100 apps | 10.5 / 14.9 / 17.3 ms | 10.2 / 14.6 / 18.5 ms |
| An app | 12.3 / 17.8 / 24.1 ms | 11.6 / 18.8 / 24.3 ms |
| Nodes | 6.1 / 9.6 / 16.6 ms | 5.8 / 10.4 / 16.0 ms |
| Check-in of a node | 27.7 / 50.7 / 61.4 ms | 27.4 / 49.0 / 61.5 ms |
| Every node back after a restart of the panel | 10.0 s | 10.0 s |
| Apps that restarted, and errors | 0 | 0 |

Machine: Intel Xeon at 2.1 GHz, 4 cores, a virtual one, on 2026-12-31. Everything of 1.0.0 was in the code, but the simulated apps do not use the new functions. On 2026-12-29, before those functions and on another machine at 2.3 GHz, the panel used 62.8 MiB and PostgreSQL 229.4 MiB at most. The time is of the API, without the network or the browser. [How to repeat it](./load-tests.md#100-apps-and-32-nodes).

## Apps that sleep without visits

An app that nobody visits [can stop, and start again with the next visit](./idle-apps.md) (#362). 20 equal apps, one visit to each after all of them were asleep:

| Apps | Memory of the 20, on | Memory of the 20, asleep | First visit, p50 / p95 | The next one, p50 |
|---|---:|---:|---:|---:|
| `nginx:alpine` | 99 MiB | 0 | 214 / 243 ms | 1 ms |
| A small server in Node 24 | 231 MiB | 0 | 365 / 385 ms | 1 ms |

The agent went from 9.2 MiB, without apps, to 13.2 MiB with 40 asleep. The containers stay on disk. The time is the one of the visitor in the same server, without a domain: the domain, the network and your app add theirs. These two apps are ready at once. One that takes 5 seconds to start makes its first visit wait 5 seconds more.

Machine: a CI runner of GitHub with an AMD EPYC 7763 (4 cores, virtual), 15.6 GiB of memory, Docker 29.4, on 2027-01-01. With 20 visits, the p95 is the second slowest. No app in a micro-VM was measured, because they cannot sleep. To repeat it, on a machine with Docker, Go, Rust and the ports 80 and 443 free:

```bash
MEASURE=20 test/smoke/idle-apps.sh
```

## Memory while someone signs in

To check a password, Norix uses 64 MiB for less than a second. This makes stolen password hashes hard to guess. Norix checks at most two passwords at the same time and gives the memory back at the end, so the panel needs up to 128 MiB more for that moment.

## Measure it yourself

```bash
python3 scripts/benchmark.py            # memory, processor, deploy time, API, and requests lost
./scripts/measure-footprint.sh          # only the binaries and a control plane that just started
```

`benchmark.py` needs Docker, Go and Rust. It starts a disposable PostgreSQL and uses its own ports, and it removes only what it created. It takes about two minutes after the build.

CI runs both on every pull request. It fails if Norix needs 500 MiB or more, if an app loses a request, or if a program passes one of these limits:

| Setting | Default (MiB) |
|---|---:|
| `NORIX_FOOTPRINT_CP_BIN_MIB` | `45` |
| `NORIX_FOOTPRINT_AGENT_BIN_MIB` | `12` |
| `NORIX_FOOTPRINT_CP_RSS_MIB` | `80` |
| `NORIX_FOOTPRINT_AGENT_RSS_MIB` | `40` |
