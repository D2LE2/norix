# ADR-008: Apps that stop when nobody visits them, and wake up with the next visit

## Status

**Accepted** (2027-01-02, by the owner; proposed 2027-01-01) · Issue [#356](https://github.com/D2LE2/norix/issues/356) · Epic [#355](https://github.com/D2LE2/norix/issues/355)

## Context

An app that nobody visits uses the same memory as one with visits. On a small server, a few tools that are opened twice a day take the place of the ones that matter. We want an app to stop after some time without visits, and to start when somebody comes, without losing that visit. It has to work with any app in a container, in any language.

It is an option of a normal app. It is off by default, and no app that exists changes with an update.

## What was measured

A server in Node 24 that answers `hello`, with 256 MB of limit, on a virtual machine with 4 processors and Docker 29.10, 20 times each. The time of `start` and `unpause` ends with the answer to the first request.

| | p50 | p95 | Memory while it is off |
|---|---|---|---|
| `docker stop` | 155 ms | 173 ms | 0 |
| `docker start`, and its first answer | 188 ms | 228 ms | |
| `docker pause` | 36 ms | 49 ms | the same as running |
| `docker unpause`, and its first answer | 35 ms | 40 ms | |

Most of a wake-up is the app itself: one in Java or a large one in PHP takes seconds.

## Decision

1. **The agent receives the visits.** While the option is on, a small proxy inside the agent listens on the port that the app already had. Caddy, the domains and the links with the port do not change. The container listens on another port, only for the server itself (`127.0.0.1`). Each connection goes to the container as it comes, without reading it: HTTP, WebSocket and downloads work as before.
2. **An open connection is a visit.** The time without visits starts when the last connection closes. So a WebSocket or a long download keeps the app on. Caddy keeps an idle connection for two minutes at most, and that is the error of the clock.
3. **Stop, and not pause.** A pause gives no memory back, and memory is the reason for this. The difference is 0.15 seconds.
4. **The first visit waits, for 60 seconds at most**, until the app passes its own health check. If it cannot start, or takes longer, the visitor gets a plain page with the code `503` and `Retry-After: 60`, without details. The owner gets the reason in the panel and a notification. After a failure, the next attempt is not before 30 seconds: many visits to a broken app cannot keep the server busy.
5. **Many visits at once cause one start.** The state of the app is behind one lock. A visit that comes while the app is stopping waits until it has stopped, and then it starts again. 1,000 connections can wait for an app; the next ones get the `503`.
6. **A connection that says nothing wakes nobody.** While the app is asleep, the agent waits for the first byte. Who only looks for open ports does not start anything.
7. **These apps cannot use it**, and Norix says why:
   - with a volume: they are usually programs that also work when nobody looks, and their backups expect them to be there;
   - with more than one replica, or with an autoscaler;
   - of a Compose file, because their services need each other;
   - without a port, because a visit would never come. A scheduled task is not a problem: it runs in a container of its own, also while the app sleeps;
   - in a micro-VM or Wasm;
   - on a node whose agent is older than this function. That agent leaves the app on, and the panel says it.
8. **What is not a visit:** the health checks of Norix, which go straight to the container and do not run while it sleeps; the checks of the domains; and the backups, which do not touch these apps.
9. **The agent works without the panel.** What is asleep, and how to wake it, is in a file of the agent. After the agent or the server starts again, a sleeping app is still asleep and a visit wakes it.
10. **Who stopped it matters.** An app that a person stopped has no proxy, so a visit never starts it. An app that fell is started again as always: only the agent can mark one as asleep, before it stops it.

The time goes from 1 minute to 24 hours. The panel offers from 5 minutes to 4 hours.

## Consequences

- All the traffic of these apps goes through the agent. When the agent starts again, as in an update, their open connections are cut and the new ones wait for about a second. The other apps do not notice.
- Turning it on or off replaces the container, in the same way as a deploy: the new one is ready before the old one leaves.
- With a firewall on the server, such as `ufw`, the port of the app needs a rule to be reached from outside. The ports that Docker opens skip the firewall, and the one of the agent does not. The domains work, because Caddy is on the same server.
- The app sees all the visits come from the server itself, as it does today behind Caddy. The address of the visitor is in `X-Forwarded-For` when the visit comes through a domain.
- An app of the same project that calls it by the name of its container does not go through the agent, so it does not wake it. It has to use the domain or the port.
- Anybody who can reach the app can wake it. That costs at most what the app costs when it is always on, because it never uses more than its limits.
- A program that speaks first, such as a mail server, does not work while asleep: see 6.

## Not chosen

- **Wasm.** It does not run a normal app in Node or Python, and many libraries for servers do not work in it. It stays as it is, Experimental.
- **Knative.** It solves the same with Kubernetes, a proxy for each app and another one in front. It is larger than all of Norix.
- **Firecracker, or a copy of the memory of a micro-VM.** It would wake in less time, but it needs KVM, and it is frozen in Norix.
- **Caddy waits and asks the panel.** The panel would have to be on for a visit to work, and the links with the port would fail.
- **Count the visits in the log of Caddy.** It does not see the visits that come by the port, and a request can arrive between the last line and the stop.
- **Leave it always on.** It is still the default.
