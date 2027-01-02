"""Against a real panel: test/smoke/sandboxes.sh runs it."""

import os
import tempfile
import unittest
from pathlib import Path

from norix import NorixClient, NorixError, Output, Result


@unittest.skipUnless(os.environ.get("NORIX_SANDBOX_PROJECT"), "NORIX_SANDBOX_PROJECT required")
class Live(unittest.TestCase):
    def test_a_sandbox_from_start_to_end(self) -> None:
        client, project = NorixClient(), os.environ["NORIX_SANDBOX_PROJECT"]
        with client.sandbox(project, memory_mb=128, env={"COLOR": "blue"}, secrets={"KEY": "hidden"}) as box:
            self.assertEqual((box.state, box.data["secretNames"]), ("running", ["KEY"]))
            done = box.run('echo "$COLOR $KEY"; cat; echo bad >&2; exit 3', stdin=b"typed")
            self.assertEqual((done.exit_code, done.stdout, done.stderr), (3, b"blue hidden\ntyped", b"bad\n"))
            self.assertTrue(box.run(["sleep", "100"], timeout=1).timed_out)
            parts = list(box.stream("echo one; sleep 1; echo two"))
            self.assertEqual(parts[:-1], [Output(b"one\n"), Output(b"two\n")])
            self.assertIsInstance(parts[-1], Result)

            with tempfile.TemporaryDirectory() as folder:
                big = Path(folder, "big")
                big.write_bytes(os.urandom(5_000_000))
                box.upload(big, "/root/a b/big")
                box.download("/root/a b/big", Path(folder, "back"))
                self.assertEqual(big.read_bytes(), Path(folder, "back").read_bytes())
            box.write("/root/run.sh", "echo hi", mode="755")
            self.assertEqual(box.read("/root/run.sh"), b"echo hi")
            self.assertEqual([(f.path, f.size, f.mode) for f in box.files() if not f.directory], [("/root/run.sh", 7, 0o755)])
            box.make_dir("/root/new")
            box.remove("/root/a b", recursive=True)

            self.assertEqual(box.stop().state, "stopped")
            with self.assertRaises(NorixError) as stopped:
                box.run("true")
            self.assertEqual(stopped.exception.reason, "NOT_RUNNING")
            self.assertEqual(box.start().state, "running")
            self.assertEqual(box.run("ls /root").text, "new\nrun.sh\n")
            box.extend(600)
            box.set_egress(["example.com:443"])
            port = box.expose(8000)
            self.assertTrue(port.url and port.token)
            box.close_port(8000)
            self.assertIn(box.id, [other.id for other in client.sandboxes(project)])
            for missing in (lambda: box.read("/no"), lambda: box.files("/no")):
                with self.assertRaisesRegex(NorixError, "does not exist"):
                    missing()
            program = box.start_process("echo before; sleep 1; echo after; exit 3")
            self.assertIn(program.id, [other.id for other in box.processes()])
            parts = list(program.follow())
            self.assertEqual((b"".join(parts[:-1]), parts[-1]), (b"before\nafter\n", 3))
            if box.tier == "microvm":
                self.assertEqual(box.pause().state, "paused")
                self.assertEqual(box.resume().state, "running")
            with box.fork(1, files_only=True)[0] as twin:
                self.assertIn("run.sh", twin.run("ls /root").text)
            with self.assertRaises(RuntimeError), box.step("break it", undo_on_error=True):
                box.run("rm -rf /root/run.sh")
                raise RuntimeError("it went wrong")
            self.assertIn("run.sh", box.run("ls /root").text)
            self.assertEqual([(it["label"], it["current"]) for it in box.checkpoints()], [("break it", True)])
        self.assertEqual(client.get_sandbox(box.id).state, "deleted")

        name = f"py-{os.urandom(4).hex()}"
        volume = client.create_volume(project, name, size_mb=32)
        template = client.build_template(project, name, steps=["echo made > /root/made"], egressMode="deny")
        self.assertEqual((template["name"], template["version"], template["state"]), (name, 1, "ready"))
        with self.assertRaisesRegex(NorixError, "ended with the code 4"):
            client.build_template(project, name, steps=["exit 4"], egressMode="deny")
        with client.sandbox(project, template="python") as lab:
            lab.run_code("x = 41")
            self.assertEqual(lab.run_code("print('hi')\nx + 1").text, "42")
            self.assertEqual(lab.run_code("1 / 0").error["name"], "ZeroDivisionError")
            self.assertTrue(lab.run_code("while True: pass", timeout=1).timed_out)
            self.assertEqual(lab.run_code("x").text, "41")
        squares = client.batch(project, ["python3", "-c", "print(int(input()) ** 2)"], [{"input": str(n)} for n in range(4)], sandbox={"template": "python"}, max_concurrency=2)
        self.assertEqual([(run.position, run.state, run.stdout) for run in squares.results()], [(n + 1, "succeeded", f"{n * n}\n") for n in range(4)])
        self.assertEqual(squares.data["summary"]["succeeded"], 4)
        squares.delete()
        with client.session(project, name) as team, client.sandbox(project, "one " + name, session_id=team["id"]) as one:
            self.assertEqual(one.data["sessionAddress"], f"one-{name}.session")
        with client.sandbox(project, template=name, volumes={name: "/srv/data"}) as made:
            made.write("/srv/data/x", "kept")
            self.assertEqual(made.run("cat /root/made /srv/data/x").text, "made\nkept")
            copy = made.snapshot(name)
        with client.sandbox(project, snapshot_id=copy["id"]) as again:
            self.assertEqual(again.run("cat /root/made; ls /srv/data").text, "made\n")
        client.delete_snapshot(copy["id"])
        client.delete_template(project, name)
        client.delete_volume(volume["id"])
        self.assertNotIn(name, [it["name"] for it in [*client.volumes(project), *client.templates(project), *client.snapshots(project)]])
        if client.get_sandbox(box.id).tier == "microvm":
            return  # The node has what the next one asks for.
        with self.assertRaises(NorixError) as refused:
            client.sandbox(project, isolation="require-microvm")
        self.assertEqual((refused.exception.code, refused.exception.reason), ("failed_precondition", "ISOLATION"))


if __name__ == "__main__":
    unittest.main()
