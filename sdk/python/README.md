# norix (Python SDK)

Run code apart from the rest, in a [sandbox](../../docs/user/sandboxes.md) of your Norix. It needs Python 3.10 and nothing else.

> Experimental: its functions may change without notice. It is not on PyPI: install it from a copy of the repository.

```bash
pip install ./sdk/python
```

```python
from norix import NorixClient, NorixError

client = NorixClient("https://panel.example.com", token="norix_pat_…")  # Or NORIX_API and NORIX_TOKEN.

# "with" destroys it at the end.
with client.sandbox("<project-id>", template="python", allow=["pypi.org:443", "files.pythonhosted.org:443"]) as box:
    box.write("/root/main.py", "print(6 * 7)")
    done = box.run("python /root/main.py")
    print(done.text, done.exit_code)

    # The output while it runs. The last one is a Result.
    for part in box.stream("pip install rich", timeout=300):
        print(part)

    box.upload("data.csv", "/root/data.csv")
    box.download("/root/out.csv", "out.csv")
    print(box.expose(8000))  # Its address and its token.
```

`run` gives a text to the shell; with a list, `box.run(["ls", "-l"])`, there is no shell. A command that ends badly is not an exception: look at `exit_code`. When Norix cannot do something, it raises `NorixError`, with a `reason` that does not change:

```python
try:
    client.sandbox("<project-id>", isolation="require-gvisor")
except NorixError as error:
    if error.reason == "ISOLATION":
        print("No node has gVisor:", error)
```

What takes time to prepare, once:

```python
client.build_template("<project-id>", "tools", base="python", steps=["pip install requests"])
with client.sandbox("<project-id>", template="tools", volumes={"data": "/data"},
                    credentials=[{"host": "api.example.com", "value": "Bearer …"}]) as box:
    server = box.start_process("python -m http.server 8000")   # In the background: follow() and signal().
    copy = box.snapshot("ready")                               # client.sandbox(project, snapshot_id=copy["id"])
    tries = box.fork(3)                                        # In a micro-VM, with their programs where they are.
    box.pause(); box.resume()
```

For the rest, `client.sandbox_api("ListSandboxUsage", projectId="…")` calls any method of the [reference](../../docs/reference/sandbox-api.md).

Also `stop`, `start`, `extend`, `set_egress`, `files`, `make_dir`, `remove`, `close_port`, and `client.sandboxes()` and `client.get_sandbox(id)`.

Tests: `PYTHONPATH=src python3 -m unittest discover tests`.
