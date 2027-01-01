# Send the audit log to another system

> **Beta.** In the panel, the CLI and the API.

Norix writes who did what: deployments, people, keys, nodes. Owners and admins read it in **Audit log**, in the menu of the panel. It can send each event to your SIEM or to a bucket **as it happens**, for the whole organization: apps, databases, [sandboxes](./sandboxes.md) and people.

| Kind | What it sends | When |
|---|---|---|
| `webhook` | JSON lines with a signature | In a few seconds |
| `syslog` | [RFC 5424](https://datatracker.ietf.org/doc/html/rfc5424), always with TLS, with the event as JSON | In a few seconds |
| `s3` | Files of JSON lines, `FOLDER/ORGANIZATION/2026/12/31-…jsonl` | Every 500 events, or 5 minutes after the first |

## Add one

Owners and admins can do it. It starts with what happens from that moment. In the panel: **Audit log → Send outside → Add a destination**. The page says if each destination is up to date or how many events are missing and why, with **Try again**. With the CLI:

```bash
norix audit add --name siem --kind webhook --address https://siem.example.com/norix
norix audit add --name splunk --kind syslog --address logs.example.com:6514
norix audit add --name archive --kind s3 --address https://s3.eu-west-1.amazonaws.com \
  --bucket my-audit --prefix norix --access-key-id AKIA… --secret-access-key @aws-key.txt
norix audit ls
```

Before it saves an `s3`, Norix writes, reads and deletes a small file there. The addresses and the keys are saved encrypted, and not shown again.

For what already happened, download it: `GET /api/ops/audit/export` gives the last 10,000 events.

## How long it stays

In the database of Norix, for ever. `NORIX_AUDIT_RETENTION_DAYS=365` in the panel deletes the events older than that, at least 30 days. **One that a destination still waits for is not deleted**, also when that destination is off.

Nobody can change or delete an event from the panel, the API or the CLI: the panel itself only has permission to read and to add. Who has the server can. For a copy that nobody can change, not even with the server, send it to an `s3` with **Object Lock** (or the retention rules of your service), with a key that can only write, read and delete without permission to remove versions. Each file is written once and never again.

## Each event

```json
{"schema":"norix.audit.v1","id":4821,"time":"2026-12-31T01:02:03.000004Z","organization_id":"…",
 "action":"workload.deployed","actor":{"id":"…","email":"ana@example.com"},
 "resource":{"type":"workload","id":"…"},"details":{"name":"web"}}
```

- `actor` is empty when Norix did it alone.
- `details` only has texts, and depends on the action. It never has the value of a secret.
- `schema` changes only if something that a program could read has changed. New actions and new details can come at any time.

For [OCSF](https://schema.ocsf.io/), it is an *API Activity* (class 6003): `time` → `time`, `action` → `api.operation`, `actor` → `actor.user.uid` and `email_addr`, `resource` → `resources[].type` and `uid`, `id` → `metadata.uid`, `details` → `unmapped`.

The signature of `webhook` is the same as the one of the [logs](./log-drains.md#http-check-the-signature): `norix audit add` shows its key once.

## If the destination does not answer

- **Nothing is lost.** The events stay in the database of Norix, and it tries again, up to every 10 minutes. When the destination returns, they arrive in order. Also after the panel starts again.
- An event can arrive **more than once**, for example when the answer of the destination was lost. Discard the ones whose `id` you already have.
- `norix audit ls` says how many wait and the last problem. When the oldest one has waited for 15 minutes, Norix sends the notification `export.late` ([notifications](./ops.md#project-notifications)).
- `norix audit off` also keeps what happens meanwhile, for when you turn it on again. `delete` does not.
- Syslog has no answer. What was on its way when a connection breaks can be lost. If you need all of it, use `webhook` or `s3`.

## Where it can send

`webhook` needs `https`. `webhook` and `syslog` cannot reach the server itself, private networks or the metadata of a cloud provider: whoever runs the panel can allow an address with `NORIX_GIT_SSRF_ALLOWLIST`. An `s3` can be in a private network, as the [place for the backups](./ops.md#where-they-are-saved), but not in the server itself.

With the API: `AuditService.ListAuditSinks`, `SaveAuditSink` and `DeleteAuditSink`. Adding, changing and deleting one is in the audit log too.
