# Sandboxes that start alone

**Español:** [es/sandbox-triggers.md](./es/sandbox-triggers.md)

A **trigger** runs a command in a new [sandbox](./sandboxes.md) each time that something comes: a signed webhook, a time, or a message of a queue. When it ends, Norix can send the result to another program. So an agent works when there is something to do, and nothing is on while it waits.

It is **Beta**. Its page in the panel comes later; now it is in the CLI and the API. It needs a node that runs sandboxes.

## A webhook

```bash
norix sandbox trigger create --project PROJECT_ID --name new-issues --webhook --event issues \
  --template my-agent --model claude --take TITLE=issue.title --result-url https://example.com/done \
  -- python3 /root/answer.py
```

It prints its id, its address and two secrets, **which are not shown again**: one signs what you send, and the other one signs the results.

**From GitHub**, in **Settings → Webhooks** of the repository: the address, the type `application/json` and the first secret. Gitea works in the same way.

**From a program of yours**, use [Standard Webhooks](https://www.standardwebhooks.com/), which has libraries for most languages, or sign the body as GitHub does:

```bash
body='{"issue":{"title":"It does not open"}}'
signature="$(printf %s "$body" | openssl dgst -sha256 -hmac "$SECRET" -r | cut -d' ' -f1)"
curl -H "X-Hub-Signature-256: sha256=$signature" -d "$body" https://panel.example.com/hooks/sandbox/TRIGGER_ID
```

| It answers | When |
|---|---|
| `202` `accepted` | It is saved, and it runs as soon as there is room |
| `202` `repeated` | This delivery was here before: it does not run again |
| `202` `ignored` | The event is not one of `--event` |
| `401` | The signature is not valid, or the trigger does not exist |
| `409`, `429` | It is paused, or 100 deliveries wait: send it again later |
| `413`, `422` | It has more than 256 KiB, or `--take` needs JSON and it is not |

The address is not a secret: without the signature, it does nothing.

## A time

```bash
norix sandbox trigger create --project PROJECT_ID --name morning --cron "0 9 * * 1-5" --time-zone Europe/Madrid \
  --template my-agent -- python3 /root/summary.py
```

The five fields are the ones of [the scheduled jobs](./cron-jobs.md). The command has the time in `NORIX_SCHEDULED_AT`. If the panel was off, the times that passed count as one.

## A queue

```bash
norix sandbox trigger create --project PROJECT_ID --name orders --nats nats://queue.example.com:4222 \
  --stream ORDERS --subject orders.new --nats-key NATS_KEY --at-once 5 -- python3 /root/order.py
```

It reads a stream of [NATS JetStream](https://docs.nats.io/nats-concepts/jetstream), from the moment when you create the trigger. `--nats-key` is the name of a variable of your terminal with a token, `user:password` or the content of a `.creds` file. Norix says to the queue that it has a message only when it is saved, and takes more only while less than 100 wait. A message that can never run, such as one with more than 256 KiB, is left out, and the list says it.

The queue can be in your private network. It cannot be in the server of the panel itself, unless who runs the panel writes it in `NORIX_GIT_SSRF_ALLOWLIST`.

## What the command gets

- **What came, in its standard input**, as it came.
- With `--take NAME=path`, a variable with a part of the JSON: `issue.title`, or `commits.0.id` for the first one of a list. Empty when it is not there.
- `NORIX_DELIVERY_ID`, `NORIX_TRIGGER_ID`, `NORIX_ATTEMPT`, and `NORIX_EVENT` with the event of GitHub.

**Norix never puts what came inside the command**, because anybody could write it. Do the same in yours: in a shell, `"$TITLE"` with quotes, and never `eval`. And an agent that reads a text from outside can be told to do something else by that text: give it only [the addresses](./sandboxes.md#internet) that it needs, and [ask before](./sandbox-approvals.md) what matters.

## The result

With `--result-url`, Norix sends a `POST` when the command ends, or when there are no more attempts:

```json
{"type": "sandbox.run.ended", "timestamp": "2027-01-02T09:00:12Z",
 "data": {"trigger": "new-issues", "run_id": "…", "delivery_id": "…", "state": "succeeded", "exit_code": 0, "stdout": "…", "stderr": "", "message": ""}}
```

It is signed as Standard Webhooks with the second secret: check it, and ignore a `webhook-id` that you have seen. If your program does not answer with a `2xx`, Norix tries 6 times in some five hours. The address cannot be of a private network, as in the [notifications](./ops.md#project-notifications).

## See what happens

```bash
norix sandbox trigger ls
norix sandbox trigger runs new-issues
norix sandbox trigger fire new-issues --input example.json    # try it
norix sandbox trigger pause new-issues                        # and resume
norix sandbox trigger renew new-issues                        # new secrets
```

What came stays 30 days; of the newest 500, also what each one wrote. The rest is as in [a batch](./sandbox-batches.md): the states, the attempts, the files to keep, the room that stays free in the nodes and the limit for all the organization. One runs at a time, unless you say another number with `--at-once`.

## Good to know

- **The same delivery runs once**, also if it comes twice. What makes it the same is the id of Standard Webhooks, the content with the signature of GitHub, the time, or its place in the queue. But if the panel stops while it runs, for example in an update, it starts again.
- The sandboxes belong to the person who made the trigger, and have the rules of the organization. If that person leaves or cannot use sandboxes any more, its runs fail, and say why.
- An organization has at most 100 triggers. Assistants cannot create them: they go on when nobody looks.

In the API: `CreateSandboxTrigger`, `ListSandboxTriggers`, `ListSandboxRuns` with `trigger_id`, `FireSandboxTrigger`, `PauseSandboxTrigger`, `RenewSandboxTriggerSecrets` and `DeleteSandboxTrigger` ([reference](../reference/sandbox-api.md)).

It was tried with signatures as the ones of GitHub and with a real NATS in CI, and not with an account of GitHub.
