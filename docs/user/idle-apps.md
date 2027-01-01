# Apps that stop without visits

An app that nobody visits can stop, and start again with the next visit. While it sleeps it uses no memory and no processor. It works with any app in a container, in any language. Español: [es/idle-apps.md](./es/idle-apps.md).

**It is in beta, and off by default.** No app changes with an update. It was tried in CI with Docker and Caddy, and not on real servers yet.

## Turn it on

In the app, **Settings → When nobody visits it**: choose **Stop it, and start it with the next visit**, and after how long. **Save** is enough, you do not have to deploy. If the app cannot use it, the same place says why.

The app is then **Running**, **Asleep** or **Waking up**, in its page and in the list of the project. Asleep is not a problem: nobody gets a notice. Its summary has the last visit, how many times it woke up today and how long the last time took, and **Start it now**. The terminal works inside of the app, so it does not open while it sleeps.

With the CLI:

```bash
norix idle on --workload-id APP_ID --after 15m   # from 1m to 24h; again, to change the time
norix idle wake --workload-id APP_ID             # start it now, without a visit
norix idle off --workload-id APP_ID              # always on, as before
```

In the API, `SetWorkloadIdle` with `workloadId` and `seconds` (0 is always on), and `WakeWorkload`. In Terraform, `idle_seconds` of `norix_workload`. An [assistant](./mcp.md) has `norix_idle`. Turning it on or off replaces the container as a deploy does: the new one is ready before the old one leaves. Changing the time does not.

`norix workloads` says `asleep` in `status`, and in `idle` the last visit, how many times it woke up today and how long the last time took. The day is the one of UTC.

**Do not use it in an app that works when nobody enters**, such as one that sends emails or looks at something every hour: nobody would wake it. Norix cannot know it. For work at a time, use a [scheduled job](./cron-jobs.md): it runs also while its app sleeps.

## What happens

```mermaid
sequenceDiagram
    participant V as Visitor
    participant C as Caddy
    participant A as Agent
    participant App
    Note over App: asleep: no memory
    V->>C: https://app.example.com
    C->>A: the port of the app
    A->>App: start, once
    App-->>A: passes its health check
    A->>App: the same connection
    App-->>V: its answer
```

- **The first visit waits**, and gets the answer of the app. Most of the wait is what the app takes to start. Many visits at once start it only once.
- **An open connection is a visit**: a WebSocket or a long download keeps the app on. Caddy keeps an idle connection for two minutes at most, so an app with a domain can stop two minutes later than you said.
- **What is not a visit:** the health checks of Norix, and somebody who connects to the port and says nothing.
- **It also works with the panel off**, and after the agent or the server starts again.
- **An app that you stopped does not start with a visit.** Only the ones that Norix put to sleep.

## If it does not wake up

A visit waits up to 60 seconds. If the app ends, or does not pass its health check in that time, the visitor gets a plain page with the code `503` and `Retry-After: 60`, without details. The app says **Does not wake up** (`failed` in the API), with the reason, **Try again** and its logs; it is also in **Home**. The event `wake.failed` goes to your [notifications](./ops.md). Norix tries again with a visit, 30 seconds later or more. An app that only needs more time goes on starting, up to 10 minutes, for the next visits.

Look at the logs of the app, fix it, and deploy it. An app that always needs more than a minute should be always on.

## Which apps can use it

Only an app in a container, with one replica and without volumes. Norix refuses the others, and says why:

| Why not | What you can do |
|---|---|
| It has a volume | Keep the data in a [database](./databases.md) or outside |
| It has more than one replica | Use one |
| It is part of a Compose file | Its services need each other |
| It is in a micro-VM or Wasm | Only containers |
| Its node has an older agent | [Update it](./nodes-agents.md). Until then, the app is always on |

With the option on, Norix also refuses a volume or more replicas, and the [autoscaler](./autoscaler.md) leaves the app alone. It needs Docker; with nerdctl the node does not offer it.

## What to know

- The traffic of these apps goes through the agent. When the agent starts again, as in an update, their open connections are cut, and the new ones wait about a second.
- The app gets its visits from the server itself. Behind Caddy nothing changes: the address of the visitor is in `X-Forwarded-For`. Somebody who uses the port of the app, and not its domain, does not appear with their address.
- **With a firewall such as `ufw`**, the port of the app needs a rule to be reached from outside: the ports of Docker skip the firewall, and this one does not. A domain works without it.
- Another app that calls it by the name of its container does not wake it. Use its domain.
- Everybody who can reach the app can wake it. That never costs more than the app always on, because its limits are the same. Each app takes up to 4,096 connections at once, and all of them together 8,192 on a node.
- An app with [limited internet](./network.md) can reach these apps by the port of the server, as it can reach the domains of that server.

The design, and what was measured: [ADR-008](../adr/ADR-008-idle-apps.md).
