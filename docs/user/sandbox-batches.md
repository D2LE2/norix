# The same work many times

**Español:** [es/sandbox-batches.md](./es/sandbox-batches.md)

A **batch** runs a command many times, each time in its own [sandbox](./sandboxes.md) and with its own input: an evaluation of an agent, tests against many cases, files to convert. You say how many go at the same time, and get the result of each one.

It is **Beta**. Its page in the panel comes later; now it is in the CLI, the API, the SDKs and [the assistants](./mcp.md). It needs a node that runs sandboxes.

## Start

```bash
# 20 times, 5 at the same time. NORIX_ITEM is the number of each one
norix sandbox batch run --project PROJECT_ID --name squares --template python --count 20 \
  -- python3 -c 'import os; n = int(os.environ["NORIX_ITEM"]); print(n * n)'

# One for each line of a file: the line is the standard input
norix sandbox batch run --project PROJECT_ID --name evals --template my-agent --lines cases.jsonl \
  --at-once 10 --timeout 300 --attempts 2 --artifact /root/report -- python3 /root/evaluate.py
```

It shows each item when it ends, and the exit code is 1 if one went wrong. You can close the terminal: the batch goes on. With `--detach` it only prints its id.

```bash
norix sandbox batch ls
norix sandbox batch results evals --state failed
norix sandbox batch artifacts evals 7 --file seven.tar.gz
norix sandbox batch cancel evals
norix sandbox batch rm evals
```

To give each item a name, a command or variables of its own, use `--items` with a JSON file: `[{"name": "short", "command": ["./test", "short"], "env": {"SEED": "1"}, "input": "…"}]`.

With the SDKs, the results come while they end:

```python
batch = client.batch(project, ["python3", "-c", "print(int(input()) ** 2)"],
                     [{"input": str(n)} for n in range(20)], sandbox={"template": "python"}, max_concurrency=10)
for run in batch.results():
    print(run.name, run.state, run.stdout)
```

## What each item has

- A new sandbox, which ends with its command. Its options are the ones of `norix sandbox create`: the template or the copy, the size, `--allow`, `--secret`, `--credential`, `--model`, `--git`. It cannot have a volume or be in a session: put the data in a [template](./sandboxes.md#templates).
- `NORIX_ITEM`, its name or its number; `NORIX_ATTEMPT`; and `NORIX_BATCH_ID`.
- Its input, up to 256 KiB.

## What comes back

| State | What it means |
|---|---|
| `waiting` | It did not start. The summary says why, if something is missing |
| `running` | It has its sandbox |
| `succeeded` | The command ended with 0 |
| `failed` | It ended with another number, or its sandbox could not start: the message says it |
| `timeout` | It took more than `--timeout`, 10 minutes if you do not say it. The others go on |
| `cancelled` | Somebody cancelled the batch |

- The last 64 KiB of its output and of its errors, without the values of `--secret`. **That is a help, not a guarantee**: a program can write a secret in another way.
- With `--artifact`, the files and folders that you say, in a `.tar.gz` of up to 100 MiB, also when the command fails. They go to the S3 of [Backups](./ops.md#where-they-are-saved), and without one the batch does not start.
- With `--attempts`, an item that fails or takes too long starts again in a new sandbox. What stays is the last attempt.
- The results stay 30 days, and the newest 200 batches.

## What it takes of your servers

- **A batch leaves a quarter of the memory and of the processors of each node free**, for your apps and for the sandboxes that people open. When there is no room, the items wait; that is not an attempt. After 7 days they fail.
- At most 50 at the same time in a batch, and 20 in all the batches of the organization together. `NORIX_SANDBOX_RUNS` in the panel changes the 20. With several batches, each one gets its turn.
- The quota of the team counts as in any sandbox, and so do the rules of the organization. A rule that needs a yes for the command stops each item until [somebody answers](./sandbox-approvals.md).
- With a [model](./sandbox-models.md), all the items spend the same budget. When it is used up, they get a `429`.
- Up to 1000 items in a batch, and 8 MiB of input in all.

## Good to know

- The sandboxes belong to the person who made the batch. If that person leaves the organization or cannot use sandboxes any more, what did not start fails.
- **An item can run twice** if the panel stops while it runs, for example in an update: it starts again in a new sandbox. Do not count on an exact number of times when it changes something outside.
- Only owners and administrators see what the items wrote.

In the API: `CreateSandboxBatch`, `GetSandboxBatch`, `ListSandboxRuns`, `CancelSandboxBatch` and `DeleteSandboxBatch`, and `GET /api/sandbox-runs/{id}/artifacts` ([reference](../reference/sandbox-api.md)).
