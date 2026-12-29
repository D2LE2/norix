# Resource footprint

How much memory, processor and disk Norix needs, measured on a real machine (#43, #542). The goal is that the panel, the agent and PostgreSQL together stay **under 500 MiB**, so that Norix fits in a small VPS and leaves the rest for your apps.

## Measured results

| Measure | No apps | 10 apps |
|---|---:|---:|
| Panel, memory | 30.5 MiB | 33.7 MiB |
| Agent, memory | 6.8 MiB | 7.7 MiB |
| PostgreSQL, memory | 37.8 MiB | 55.3 MiB |
| **All of Norix, memory** | **75.1 MiB** | **96.7 MiB** |
| Panel, processor | 0.7 % of a core | 2.3 % of a core |
| Agent, processor | 0.1 % of a core | 0.2 % of a core |

| Measure | Result |
|---|---:|
| Panel binary (includes the web panel) | 31.2 MiB |
| Agent binary | 5.8 MiB |
| From deploy to the first HTTP 200, median of 10 | 3.6 s |
| API, list 10 apps, p50 / p95 | 3.6 / 6.7 ms |
| Failed requests to an app while Norix is killed 6 times | 0 of 927 |

Machine: AMD A9-9410 (2 cores, 2016), 7.2 GiB of memory, Debian 13, Docker 29.7, on 2026-12-25. A newer server gives better times.

The memory of your apps, of the Caddy proxy and of the builds is not included. A build can use much more than Norix: see [Scale limits](./scale-limits.md).

## 100 apps and 32 nodes

The [scale limits](./scale-limits.md) that Norix supports, with simulated nodes (#679):

| Measure | 10 minutes | An hour |
|---|---:|---:|
| Panel, memory at most | 61.9 MiB | 62.8 MiB |
| PostgreSQL, memory at most | 229.4 MiB | 226.3 MiB |
| Memory of the panel, last third against the first | +2.9 % | -0.7 % |
| Panel, processor | 12.4 % of a core | 13.3 % of a core |
| PostgreSQL, processor | 20.2 % of a core | 22.9 % of a core |
| Connections to PostgreSQL, at most | 19 | 19 |
| Home, p50 / p95 / p99 | 5.0 / 7.2 / 7.9 ms | 5.0 / 13.7 / 25.7 ms |
| Projects | 1.7 / 2.5 / 4.4 ms | 2.2 / 6.2 / 10.8 ms |
| A project with its 100 apps | 9.1 / 12.1 / 14.6 ms | 10.2 / 24.0 / 37.0 ms |
| An app | 9.7 / 14.5 / 20.6 ms | 12.0 / 32.8 / 53.4 ms |
| Nodes | 4.0 / 8.8 / 14.8 ms | 5.1 / 14.1 / 26.3 ms |
| Check-in of a node | 19.7 / 32.7 / 44.5 ms | 25.5 / 59.8 / 101.1 ms |
| Every node back after a restart of the panel | 9.9 s | 9.4 s |
| Apps that restarted, and errors | 0 | 0 |

Machine: Intel Xeon at 2.3 GHz, 4 cores, a virtual one, on 2026-12-29. During the hour, the machine was also building other things, so its times are the worse ones. The time is of the API, without the network or the browser. [How to repeat it](./load-tests.md#100-apps-and-32-nodes).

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
