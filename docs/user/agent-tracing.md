# The traces of an assistant

**Español:** [es/agent-tracing.md](./es/agent-tracing.md)

See what an assistant, or any program, did in its [sandbox](./sandboxes.md): each command, each request to its model and each place where it went, in order and with its time. Norix sends it with OpenTelemetry to the place that you choose, such as Jaeger, Grafana Tempo or an OpenTelemetry Collector, and keeps nothing itself.

It is **Beta**, and off until you add a destination that asks for it. Update the agents too.

## Start

1. Have a place that takes traces with OTLP over HTTP. To try it, Jaeger is one command on a server that your nodes can reach:

   ```bash
   docker run -d --name jaeger -p 16686:16686 -p 4318:4318 jaegertracing/jaeger:2.11.0
   ```

   It has no password: do not leave those ports open to the internet.
2. In the panel, open **Metrics → Send the logs outside → Add a destination**, choose OpenTelemetry, write the address, such as `http://10.0.0.5:4318`, and mark **What the sandboxes do, as traces**.
3. Use a sandbox. In less than a minute, its trace is there: look for the service with the name of the sandbox.

If the destination is in a private network, whoever runs the panel allows it first: see [where it can send](./log-drains.md#where-it-can-send).

With the CLI:

```bash
norix drains add --name jaeger --kind otlp --sandbox-traces --address https://otel.example.com:4318
```

With `--project`, only the sandboxes of that project. In the API it is `sandbox_traces` in `MetricsService.SaveLogDrain`. The same destination can also take [what the commands write](./log-drains.md#the-output-of-the-sandboxes).

## What a trace has

| Span | When | What it says |
|---|---|---|
| `sandbox` | The first of each sandbox | Everything without another trace is under it |
| `sandbox.exec` | A command or a terminal | Its program, its exit code, and if it passed its time |
| `chat <model>`, `embeddings <model>` | A request to [its model](./sandbox-models.md) | The tokens, with the [names of OpenTelemetry for AI](https://opentelemetry.io/docs/specs/semconv/gen-ai/) |
| `egress.request` | It went to a place, or the rules did not let it | The place, and if it was allowed |
| `sandbox.approval` | It [asked a person](./sandbox-approvals.md) | What for, and the answer. The question about a command of the API is only in the audit log |
| `sandbox.checkpoint` | A [copy](./sandboxes.md#copies) | The copy, and if it has the memory |

**What does not go:** the arguments of a command, what it writes, the questions and the answers of the model, the addresses inside a site, and the keys. When nobody knows how many tokens a request used, `norix.usage.known` is `false`, and there is no number.

## In the trace of your program

If your program already has a trace, its sandboxes can be part of it. Send the header [`traceparent`](https://www.w3.org/TR/trace-context/) with the request that runs the command. The libraries of OpenTelemetry for HTTP do it by themselves:

```bash
curl https://norix.example.com/api/v1.SandboxService/ExecSandbox \
  -H "Authorization: Bearer $NORIX_TOKEN" -H "Content-Type: application/json" \
  -H "traceparent: 00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01" \
  -d '{"id":"SANDBOX_ID","command":["python","agent.py"]}'
```

The variable `TRACEPARENT` of the command does the same, also with the CLI:

```bash
norix sandbox exec --id SANDBOX_ID --env TRACEPARENT=00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01 -- python agent.py
```

Each command receives its own `TRACEPARENT`. If the program inside uses it, and sends it in its requests to the model, each request is under the step that made it.

## Limits

- The node looks at the connections every few seconds. Several to the same place are one span, with how many there were. If two commands ran at once, the span is under what they have in common, because nobody knows which one it was.
- The program inside can write any `traceparent` in its requests. So it chooses where its own spans go, and not what they say.
- All the sandboxes of a node share 2 MB every 5 seconds, together with what their commands write. The rest counts as lost in `norix drains ls`.
- The commands that were running when the agent starts again have no span.
- The sandboxes [on the server of the panel](./sandboxes.md#without-a-node-on-the-server-of-the-panel) send nothing.
- Jaeger 2.11 was tried by hand with a whole trace. The other destinations are not tried.
