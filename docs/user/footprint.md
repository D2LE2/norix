# Resource footprint

How much memory, processor and disk Norix needs, measured on a real machine (#43, #542). The goal is that the control plane, the agent and PostgreSQL together stay **under 500 MiB**, so that Norix fits in a small VPS and leaves the rest for your applications.

## Measured results

| Measure | No applications | 10 applications |
|---|---:|---:|
| Control plane, memory | 30.5 MiB | 33.7 MiB |
| Agent, memory | 6.8 MiB | 7.7 MiB |
| PostgreSQL, memory | 37.8 MiB | 55.3 MiB |
| **All of Norix, memory** | **75.1 MiB** | **96.7 MiB** |
| Control plane, processor | 0.7 % of a core | 2.3 % of a core |
| Agent, processor | 0.1 % of a core | 0.2 % of a core |

| Measure | Result |
|---|---:|
| Control plane binary (includes the web panel) | 31.2 MiB |
| Agent binary | 5.8 MiB |
| From deploy to the first HTTP 200, median of 10 | 3.6 s |
| API, list 10 applications, p50 / p95 | 3.6 / 6.7 ms |
| Failed requests to an application while Norix is killed 6 times | 0 of 927 |

Machine: AMD A9-9410 (2 cores, 2016), 7.2 GiB of memory, Debian 13, Docker 29.7, on 2026-12-25. A newer server gives better times.

The memory of your applications, of the Caddy proxy and of the builds is not included. A build can use much more than Norix: see [Scale limits](./scale-limits.md).

## Memory while someone signs in

To check a password, Norix uses 64 MiB for less than a second. This makes stolen password hashes hard to guess. Norix checks at most two passwords at the same time and gives the memory back at the end, so the control plane needs up to 128 MiB more for that moment.

## Measure it yourself

```bash
python3 scripts/benchmark.py            # memory, processor, deploy time, API, and requests lost
./scripts/measure-footprint.sh          # only the binaries and a control plane that just started
```

`benchmark.py` needs Docker, Go and Rust. It starts a disposable PostgreSQL and uses its own ports, and it removes only what it created. It takes about two minutes after the build.

CI runs both on every pull request. It fails if Norix needs 500 MiB or more, if an application loses a request, or if a program passes one of these limits:

| Setting | Default (MiB) |
|---|---:|
| `NORIX_FOOTPRINT_CP_BIN_MIB` | `45` |
| `NORIX_FOOTPRINT_AGENT_BIN_MIB` | `12` |
| `NORIX_FOOTPRINT_CP_RSS_MIB` | `80` |
| `NORIX_FOOTPRINT_AGENT_RSS_MIB` | `40` |
