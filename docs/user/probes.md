# Liveness / readiness probes

Each app can define HTTP, TCP, or exec probes (Kubernetes-style). Defaults: readiness HTTP `GET /` on the published host port; liveness off.

> An app that is not a website, such as a database, stays `unready` with the default. Set readiness to `tcp`.

## Behaviour

| Probe | On failure |
|---|---|
| **Readiness** | Replica status becomes `unready`; domain/edge routes are removed until ready again. Container stays up. |
| **Liveness** | After `failure_threshold` failures in a row, the agent replaces the container with a new one from the same image. |

These fields change liveness:

| Field | Default | Meaning |
|---|---|---|
| `failure_threshold` | 3 | Failures in a row before the restart. One success starts the count again. |
| `initial_delay_seconds` | 0 | Time without checks after the agent first sees the container running. |
| `period_seconds` | 10 | Least time between two checks. The agent checks with each check-in, so it can be a little longer. |
| `timeout_seconds` | 3 | Time to answer. Readiness uses it too. |

The count is in the memory of the agent: if the agent restarts, it starts again. Readiness does not wait for a number of failures.

If the JSON has a mistake or a type that does not exist, saving fails and says why.

Rolling updates (#15) reuse the readiness HTTP path (or TCP if path empty).

## Configure (UI)

App → **Settings** → **How to check that it works**: open a page, connect to the port, or do not check. For anything else, such as a command, a liveness check or other times, choose **Advanced (JSON)**. Example:

```json
{
  "readiness": { "type": "http", "path": "/healthz", "period_seconds": 10, "timeout_seconds": 3, "failure_threshold": 3 },
  "liveness": { "type": "tcp", "port": 0, "period_seconds": 15 }
}
```

`port: 0` means the app host port. Exec:

```json
{ "readiness": { "type": "exec", "command": ["wget", "-qO-", "http://127.0.0.1/healthz"] }, "liveness": { "type": "none" } }
```

## Status

The API gives `ready` and the last `probe_status_json` from the agent (`readiness`/`liveness` = `pass`|`fail`|`none`, and `waiting` for a liveness that has not been checked yet).
