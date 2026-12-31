# An assistant that writes code, in a sandbox

An example that you can run in five minutes: a program that writes code, installs what it needs, runs the tests, corrects what fails and starts a server, all inside a [sandbox](./sandboxes.md) (Beta). If the code does something wrong, it happens there and not on your computer.

It has no model of AI, so it needs no key and it always does the same. The answers are written by hand in one function, and that is where yours goes.

## What you need

- A panel with [a node for sandboxes](./sandboxes.md#start).
- Python 3.10 or newer on your computer, and a copy of this repository.
- A [personal access token](./access.md#personal-access-tokens) that can write.
- The id of a project: it is in the address of its page.

## Run it

```bash
git clone https://github.com/D2LE2/norix && cd norix
python3 -m venv .venv && . .venv/bin/activate
pip install ./sdk/python

export NORIX_API=https://panel.example.com
export NORIX_TOKEN=norix_pat_…
python3 examples/sandbox-agent-demo/agent.py <project-id>
```

You see each decision and what came back:

```text
sdk-1f0c9a7d3e: microvm
I need something to run the tests.
  $ pip install --quiet --root-user-action=ignore pytest
First, what it has to do.
  wrote /work/test_app.py
And the program.
  wrote /work/app.py
Does it work?
  $ cd /work && python -m pytest -q
  | FAILED test_app.py::test_total - AssertionError: …
The test says that the units do not count. I correct it.
  wrote /work/app.py
Does it work?
  $ cd /work && python -m pytest -q
  | 1 passed in 0.01s
The tests pass. I start the server.
  | {"total": 5.0}
It answers. I finished.
```

The first line says the isolation that your node gave it. At the end, the sandbox goes away with everything inside.

## Use your model

Open [`agent.py`](../../examples/sandbox-agent-demo/agent.py) and change `next_step(history)`. It gets what was done, with its results, and returns why, what to do (`write`, `run`, `serve` or `end`) and with what. Send `history` to your model and return its answer in that shape.

The rest already does what an assistant needs:

- **It only reaches the packages of Python** (`allow=["@python"]`), and not your network. Your model is called from your computer, so its key is never in the sandbox. If the code needs a key, [the node can add it](./sandboxes.md#keys-that-the-sandbox-never-has) without giving it to the sandbox.
- **It ends**: after 20 steps, or after 15 minutes if your program stops in the middle.

To start faster, put the packages in a [template](./sandboxes.md#templates). To open a program such as Claude Code or Codex in a sandbox, see [Coding agents](./sandboxes.md#coding-agents).
