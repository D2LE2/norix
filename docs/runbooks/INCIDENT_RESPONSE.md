# When something goes wrong

[Español](./INCIDENT_RESPONSE.es.md)

For any incident of an installation of Norix. What each alert means and what to look at is in [`SLO.md`](./SLO.md). A security problem of Norix itself goes to [`SECURITY.md`](../../SECURITY.md), never to a public issue.

## How serious it is

| Level | What happens | Examples | Start |
|---|---|---|---|
| **1** | Users lose service or data, or somebody can see what they should not | Apps down on a node, a lost database, a leaked token | Now, at any hour |
| **2** | The apps answer, but you cannot manage them | The panel is down, all deployments fail | In one hour |
| **3** | One thing fails and there is another way | One app does not deploy, no recent backup | Next working day |

If you are not sure, choose the more serious one. You can lower it later.

## Who does what

In a small team one person has all the roles. Say out loud who has each one.

- **Lead**: decides, and asks for help. Does not type commands if there is somebody else for that.
- **Hands**: the only person who changes the servers. Says each change before making it.
- **Voice**: writes to the affected people: what fails, what works, and when the next message comes, even if there is no news.

## Steps

1. Write down the time, what you see, and the level.
2. **Stop the damage before looking for the cause.** Go back to the previous version, cordon the node, or revoke the token.
3. Before you change something, keep the evidence: the logs of the panel and the agent (`docker logs norix-control-plane-1 > panel.log 2>&1`), and the audit, which you can download in **Access**.
4. If there may be data loss, make a backup of what is left before you touch it.
5. If the server of the panel is lost: [`DISASTER_RECOVERY.md`](./DISASTER_RECOVERY.md).
6. When it works again, watch it for 30 minutes before you close it.
7. For levels 1 and 2, write the postmortem in the next 5 days.

If a secret leaked: revoke the tokens in **Access**, change the variables that somebody could read, and deploy those apps again. Changing `NORIX_BUILD_SECRETS_KEY` needs more steps: [`S7_OPERATIONS.md`](./S7_OPERATIONS.md#rotate-secrets).

## Postmortem

It looks for what let the failure happen, not for who did it. Remove secrets and names of customers before you share it. A real example: [the drill of 2026-12](./DISASTER_RECOVERY.md#the-drill-of-2026-12).

```markdown
# <date>: <what happened, in one sentence>

- Level, start, detection, end:
- Who was affected, and how:
- Data lost:

## Times
- hh:mm  what happened, or what somebody did

## Causes
What failed, and why nothing stopped it before.

## What went well, and what did not

## Changes
| What | Who | Until when |
|---|---|---|
```
