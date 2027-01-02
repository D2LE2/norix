# Logs and metrics outside of Norix

> **Beta.** In the panel, the CLI and the API.

Norix keeps the last lines of each app, to look at them now. A **drain** sends all of them to the place where your team already looks: Grafana Loki, Datadog, a syslog server, or your own.

| Kind | What it sends | For |
|---|---|---|
| `http` | Logs, as JSON lines with a signature | A server of yours, or a service that accepts JSON |
| `syslog` | Logs, [RFC 5424](https://datatracker.ietf.org/doc/html/rfc5424) always with TLS | A SIEM, or a syslog server |
| `otlp` | Logs, metrics and traces, with [OpenTelemetry](https://opentelemetry.io/docs/specs/otlp/) over HTTP | Grafana, Datadog, an OpenTelemetry Collector |

The **nodes** send, not the panel, so each one needs to reach the destination. Update the agents too: an older one sends nothing. They need Docker.

## Add one

Owners and admins can do it. In the panel: **Metrics → Send the logs outside → Add a destination**, or **Keep them outside** in the log of an app. Choose the type, its address and which apps. The page of each destination says what each node sent, what waits and what was lost, and there you can stop it or delete it.

With the CLI:

```bash
norix drains add --name grafana --kind otlp --logs --metrics \
  --address https://otlp-gateway-prod-eu-west-2.grafana.net/otlp \
  --header "Authorization=@grafana-key.txt"
norix drains ls
```

- Without `--project`, it takes all the apps of the organization. With `--project`, and also `--workload-id`, only those.
- `--header NAME=@FILE` reads the value from a file, so the key does not stay in the history of your terminal. Norix saves the address and the headers encrypted, and does not show them again.
- It starts with what the apps write from about a minute before. A node takes up to a minute to know about a new drain.
- To stop a destination, or to delete it, also deletes what was waiting for it on the nodes.
- `norix drains ls` says what each node sent, what was lost, what waits, and the last problem.

With the API: `MetricsService.ListLogDrains`, `SaveLogDrain` and `DeleteLogDrain`. The changes are in the audit log.

## If the destination does not answer

**The apps never wait for it.** Each node keeps what it could not send on its disk, and tries again: after 5 seconds, and then less often, up to every 5 minutes.

- All the drains of a node share 100 MB. Change it with `NORIX_LOG_DRAIN_BUFFER_MB` in the settings of the agent. When there is no more space, the oldest lines go, and `norix drains ls` counts them as lost.
- If nothing arrives for 15 minutes, Norix sends the notification `export.late` ([notifications](./ops.md#project-notifications)).
- A line can arrive twice, when the answer of the destination was lost. With `http`, the header `X-Norix-Delivery` is the same in both.
- If the destination answers `400`, `413` or `422`, it does not want those lines, and they are not tried again.
- Syslog has no answer. What was on its way when a connection breaks can be lost without being counted.
- If a container is removed, its last lines go only if the node read them before: it reads every 5 seconds.
- Docker cuts a line each 16 KiB, and each part goes as a line. Of one of more than 2 MB, the end does not go, and it counts as discarded.

## `http`: check the signature

Each delivery is a `POST` with one JSON object in each line: `time`, `message`, `stream`, `app`, `app_id`, `instance`, `project`, `project_id`, `environment`, `organization_id` and `node`.

`norix drains add` shows the key of the signature **once**. The header is `X-Norix-Signature: t=<seconds>,v1=<signature>`, and the signature is the HMAC-SHA256 of `<seconds>.<body>`:

```python
import hashlib, hmac, time

def is_from_norix(key: str, header: str, body: bytes) -> bool:
    stamp, given = (part.split("=", 1)[1] for part in header.split(","))
    good = hmac.new(key.encode(), stamp.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(good, given) and abs(time.time() - int(stamp)) < 300
```

## Examples

**An OpenTelemetry Collector**, which can send them to almost anything:

```bash
norix drains add --name collector --kind otlp --logs --metrics --address https://otel.example.com:4318
```

**Grafana Loki** of your own, 3.0 or later:

```bash
norix drains add --name loki --kind otlp --address https://loki.example.com/otlp --header "X-Scope-OrgID=norix"
```

**Datadog** (the address depends on your region):

```bash
norix drains add --name datadog --kind otlp --address https://http-intake.logs.datadoghq.eu/api/v2/otlp --header "dd-api-key=@datadog-key.txt"
```

**A syslog server**. Its certificate has to be of a public authority:

```bash
norix drains add --name siem --kind syslog --address logs.example.com:6514
```

The Collector is tested in CI. Loki, Grafana Cloud and Datadog are written from their documentation, and nobody has tried them with a real account.

## Metrics and traces

`--metrics` sends, every minute and for each copy of an app, `container.cpu.time`, `container.memory.usage` and `container.network.io`.

`--traces` is different: **your app sends its own traces**, because only the app knows what it does. It needs `--project`. In its next deploy, each app of the project receives the variables that the libraries of OpenTelemetry read (`OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` and its headers). So **who can see the variables of those apps can see the key of the destination**. If the app already has a variable `OTEL_EXPORTER_OTLP_…`, Norix adds nothing.

## The output of the sandboxes

Norix does not keep what the commands write in the [sandboxes](./sandboxes.md). A drain can send it: choose **What commands write in the sandboxes**, or use `--sandboxes`. It is off by default.

```bash
norix drains add --name sandboxes --kind otlp --sandboxes --address https://otel.example.com:4318
```

- It sends the output of the commands that people, programs and assistants run, also [in the background](./sandboxes.md#programs-in-the-background). **If a command writes a password, it goes too.**
- With `--project`, only the sandboxes of that project. It cannot be of only one app.
- With `http`, each line has `sandbox` and `sandbox_id` in place of `app` and `app_id`. With `otlp`, `norix.sandbox.id`. `instance` is different for each command.
- A node takes up to 2 MB of output every 5 seconds from all its sandboxes, and less if the lines are short. The rest counts as lost. A drain only for the sandboxes keeps them away from the space of the logs of your apps.
- When the agent starts again, the programs that were already running stop sending.

## What the sandboxes do, as traces

`--sandbox-traces`, or **What the sandboxes do, as traces** in the panel, sends each command, each request to a model with its tokens, and each place where a sandbox went. Only with `otlp`. See [the traces of an assistant](./agent-tracing.md).

## Where it can send

A drain cannot reach the server itself, private networks, or the metadata of a cloud provider. The node checks it in each delivery, and follows no redirects. If your destination is in a private network, whoever runs the panel adds its name or its range to `NORIX_GIT_SSRF_ALLOWLIST` in the settings of the panel. It is the same list as for the repositories and the webhooks.

## What does not go

- The terminals of a [sandbox](./sandboxes.md), the files that you copy, and the sandboxes that run [on the server of the panel](./sandboxes.md#without-a-node-on-the-server-of-the-panel).
- The output of the [scheduled jobs](./cron-jobs.md), the builds and the databases.
- The logs of Norix itself. For who did what, see the audit log.
