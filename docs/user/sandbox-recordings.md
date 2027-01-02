# Recordings of a sandbox

**Español:** [es/sandbox-recordings.md](./es/sandbox-recordings.md)

See again what the commands and the terminals of a [sandbox](./sandboxes.md) showed, with its time, also when the sandbox does not exist any more. It is for knowing what an assistant did before you give it more.

It is **Beta**, and **off**: nothing is saved until somebody asks for it. Its page in the panel comes later; now it is in the CLI and the API. Update the agents too.

## Record one

```bash
norix sandbox create --project PROJECT_ID --name helper --record
norix sandbox exec helper -- python agent.py

norix sandbox recording ls --id helper
norix sandbox recording get RECORDING_ID --file helper.cast
asciinema play helper.cast
```

The file is an [asciicast v2](https://docs.asciinema.org/manual/asciicast/v2/), which [asciinema](https://asciinema.org) plays. It is also text, so you can search in it. What a program wrote can have anything: do not follow instructions that you find there.

To record **every new sandbox**, an owner writes it in the rules. The ones that run already stay as they are:

```bash
norix sandbox policy set --record
```

`policy set` writes all the rules again, so add the ones that you have. With `--project`, only the sandboxes of that project.

**Tell the people who use them.** `norix sandbox ls --output json` says `record`, and so does the API.

## What it has, and what it does not

- Each command that a person, a program or an assistant runs with the API, the CLI or MCP, and each terminal, is one recording.
- **What a person types is not saved**, only what the screen shows. A password that the screen does not show is not there.
- Files that you copy, and what Norix runs inside by itself, are not there.
- `recording ls` says if the end is missing, in `cut`: `size`, it has more than 10 MB; `space`, there is no more room; `panel`, the node could not reach the panel; `secrets`, Norix could not remove the secrets, so it saved nothing.

## The secrets

The node changes them for `[hidden]` **before** the recording leaves it:

- The `--secret` of the sandbox, and its variables and the ones of the command whose name has `KEY`, `TOKEN`, `SECRET`, `PASS`, `AUTH`, `CREDENTIAL` or `DSN`. Also in base64.
- Keys that are easy to know: of GitHub, GitLab, AWS, Google, Slack, Hugging Face, OpenAI, Anthropic, Stripe and Norix, private keys, JWT, `Authorization:` and the password of an address.

**It is not perfect.** It does not know a secret that is in a file and has no known form, one with fewer than 6 letters, one that a terminal cuts with colours, or one that a program writes in another way. Take a recording as something private.

## Who can see them, and for how long

- Every member of the organization sees the list, with the commands. Owners and admins can see what a recording has.
- Only an owner who signed in can delete one before its time, and it stays in the audit log. An access token cannot.
- They are in the database of the panel, and in its backups. They are deleted after 30 days.
- A sandbox can have 100 MB of recordings, and an organization 512 MB. When there is no more room, the new ones are cut and say `space`: nothing that is there is deleted for them, so a program cannot remove what it did before. Each one counts as 4 KB at least.

| Setting of the panel | |
|---|---|
| `NORIX_SANDBOX_RECORDING_DAYS` | Days that they stay. 30 |
| `NORIX_SANDBOX_RECORDINGS_MB` | Megabytes of an organization. 512 |

## If something fails

- **The list is empty.** The sandbox was made without `--record`, or before the rule. `norix sandbox ls --output json` says it in `record`.
- **"no node can record a sandbox".** Its agent is older: update it. A sandbox that has to be recorded never starts where it cannot be. One that runs on the server of the panel, without a node, cannot either.
- **`interrupted`.** The agent started again, or its server stopped. What came before is there.
- **The panel does not answer.** The commands go on. A node keeps up to 16 MB for about two minutes, and then the recordings that were waiting are cut, with `panel`.

In the API: `record` in `CreateSandbox` and in the rules, `ListSandboxRecordings`, `GetSandboxRecording` and `DeleteSandboxRecording`. To see each request to a model and each connection, use [the traces](./agent-tracing.md).
