# Updates without downtime

When you deploy an app that is already running, Norix starts the new container before it stops the old one:

1. The new container starts on a free temporary port.
2. Norix waits until it is ready: HTTP, TCP or your own command, as set in **Health checks**.
3. The proxy sends the traffic of the domain to the new container.
4. The old container gets its stop signal, finishes its requests and is removed.

If the new container does not start, or never becomes ready, the old one keeps working and the deploy shows the error.

## Use a domain

The port on the server changes with every update, because two containers cannot have the same one. A [domain](./domains.md) always reaches the right container.

If you need a fixed port, set **Preferred host port**. Norix then stops the old container before it starts the new one, so there is a short cut.

## Apps that stop before they start

| Case | Why |
|---|---|
| `update_strategy` is `recreate` | You chose it |
| The app has a [persistent volume](./volumes.md) | Two containers writing the same data can damage it |
| The app has a preferred host port, or is a public service of a Compose stack | Two containers cannot have the same port |

The cut lasts as long as the new container takes to start. The proxy holds the requests of the domain for up to 5 seconds before it answers with an error. If the new container does not start, Norix starts the previous one again.

## Several replicas

A domain shares its traffic among the ready replicas on the same server as the first one. Replicas on other servers do not get traffic from the domain yet.

## Settings (Configuration)

| Field | Default | Meaning |
|---|---|---|
| `update_strategy` | `rolling` | `rolling` starts before it stops; `recreate` stops before it starts |
| `max_surge` | `1` | Reserves the temporary port. `0` together with `max_unavailable` `0` counts as `1` |
| `max_unavailable` | `0` | Reserved for updates in groups. It has no effect yet |

## Good to know

- With several servers, a deployment may place the app on another one with more room, unless you chose its server in **Settings** or it has a persistent volume. The old copy stops when the new one works.
- During an update, the app uses the memory of two containers.
- Close connections when your app gets `SIGTERM`. Docker waits 10 seconds before it kills the container.
- To go back to an earlier version, see [releases and going back to a version](./releases-rollback.md).
