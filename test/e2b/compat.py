# The same as compat.ts, with the official SDK for Python: it sends binary messages where the other one sends JSON.
from e2b import CommandExitException, Sandbox

with Sandbox.create(timeout=120, envs={"WHO": "norix"}, memory_mb=128) as box:
    said = box.commands.run('echo "hello $WHO"; echo bad >&2')
    assert (said.exit_code, said.stdout, said.stderr) == (0, "hello norix\n", "bad\n"), said
    try:
        box.commands.run("exit 7")
        raise AssertionError("it ended well")
    except CommandExitException as error:
        assert error.exit_code == 7
    behind = box.commands.run("exec sleep 600", background=True)
    assert behind.kill() is True
    box.files.write("notes/a b.txt", "ñandú\n")
    assert box.files.read("/root/notes/a b.txt") == "ñandú\n"
    assert [entry.path for entry in box.files.list("notes")] == ["/root/notes/a b.txt"]
    assert box.files.exists("notes/other") is False
    assert box.is_running() is True
    assert Sandbox.connect(box.sandbox_id).commands.run("echo again").stdout == "again\n"
assert box.is_running() is False
print("the Python SDK of E2B works")
