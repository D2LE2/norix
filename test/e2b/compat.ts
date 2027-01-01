// The official SDK of E2B, against Norix (#417). It uses only what docs/user/e2b-compat.md says that works, and it
// checks that the rest fails with a clear message. E2B_API_URL, E2B_SANDBOX_URL and E2B_API_KEY say where.
import assert from "node:assert/strict";
import { FileNotFoundError, Sandbox, SandboxNotFoundError, SandboxNotRunningError } from "e2b";

const box = await Sandbox.create({ timeoutMs: 120_000, envs: { WHO: "norix" }, memoryMB: 128 });
try {
  const said = await box.commands.run('echo "hello $WHO"; echo bad >&2');
  assert.deepEqual([said.exitCode, said.stdout, said.stderr], [0, "hello norix\n", "bad\n"]);
  await assert.rejects(box.commands.run("exit 7"), { name: "CommandExitError", exitCode: 7 });
  await assert.rejects(box.commands.run("sleep 60", { timeoutMs: 1500 }), { name: "TimeoutError" });
  const where = await box.commands.run("pwd; echo $MORE", { cwd: "/tmp", envs: { MORE: "yes" } });
  assert.equal(where.stdout, "/tmp\nyes\n");

  const seen: string[] = [];
  const behind = await box.commands.run("echo ready; exec sleep 600", { background: true, onStdout: (text) => void seen.push(text) });
  while (!seen.join("").includes("ready")) await new Promise((next) => setTimeout(next, 50));
  assert.equal(await box.commands.kill(behind.pid), true);
  await assert.rejects(behind.wait(), { name: "CommandExitError", exitCode: 137 });
  assert.equal(await box.commands.kill(behind.pid), false);

  await box.files.write("notes/a b.txt", "ñandú\n");
  assert.equal((await box.commands.run("cat '/root/notes/a b.txt'")).stdout, "ñandú\n");
  assert.equal(await box.files.read("/root/notes/a b.txt"), "ñandú\n");
  const big = crypto.getRandomValues(new Uint8Array(60_000));
  await box.files.write([{ path: "/root/notes/one", data: big.buffer }, { path: "/root/notes/deep/two", data: "2" }]);
  assert.deepEqual(await box.files.read("/root/notes/one", { format: "bytes" }), big);
  await box.files.write("/root/notes/zip", "x".repeat(100_000), { gzip: true });
  assert.equal((await box.files.getInfo("/root/notes/zip")).size, 100_000);
  await box.files.write("/root/notes/empty", "");
  assert.equal(await box.files.read("/root/notes/empty"), "");
  const names = async (depth: number) => (await box.files.list("notes", { depth })).map((it) => `${it.type} ${it.path}`).sort();
  assert.deepEqual(await names(1), ["dir /root/notes/deep", "file /root/notes/a b.txt", "file /root/notes/empty", "file /root/notes/one", "file /root/notes/zip"]);
  assert.ok((await names(2)).includes("file /root/notes/deep/two"));
  assert.equal(await box.files.makeDir("notes/new"), true);
  assert.equal(await box.files.makeDir("notes/new"), false);
  assert.equal((await box.files.rename("notes/one", "notes/new/1")).path, "/root/notes/new/1");
  assert.equal(await box.files.exists("notes/one"), false);
  await box.files.remove("notes");
  assert.equal(await box.files.exists("notes"), false);
  await assert.rejects(box.files.read("/root/notes/one"), FileNotFoundError);

  assert.equal(await box.isRunning(), true);
  const info = await box.getInfo();
  assert.deepEqual([info.sandboxId, info.state, info.memoryMB, info.templateId], [box.sandboxId, "running", 128, "blank"]);
  await box.setTimeout(600_000);
  assert.ok((await box.getInfo()).endAt.getTime() > Date.now() + 500_000);
  const again = await Sandbox.connect(box.sandboxId);
  assert.equal((await again.commands.run("echo again")).stdout, "again\n");
  assert.ok((await Sandbox.list().nextItems()).some((it) => it.sandboxId === box.sandboxId));

  // What Norix does not have says so.
  await assert.rejects(Sandbox.create({ metadata: { a: "b" } }), /metadata: this part of E2B is not in Norix/);
  await assert.rejects(box.commands.run("true", { user: "somebody" }), /run as root/);
  await assert.rejects(box.commands.list(), /unimplemented/);
  await assert.rejects(box.files.watchDir("/root", () => {}), /unimplemented/);
  await assert.rejects(Sandbox.create({ apiKey: "norix_pat_wrong" }), { name: "AuthenticationError" });
} catch (error) {
  await box.kill();
  throw error;
}
assert.equal(await box.kill(), true);
assert.equal(await box.isRunning(), false);
assert.equal(await box.kill(), false);
await assert.rejects(Sandbox.getInfo(box.sandboxId), SandboxNotFoundError);
await assert.rejects(box.commands.run("true"), SandboxNotRunningError);
// A pause has all the time, and who connects again says how much is left.
const sleeper = await Sandbox.create({ timeoutMs: 60_000, memoryMB: 128 });
try {
  await sleeper.pause({ mode: "filesystem" });
  const paused = await Sandbox.getInfo(sleeper.sandboxId);
  assert.ok(paused.endAt.getTime() > Date.now() + 86_400_000, `a pause ends ${paused.endAt}`);
  const back = await Sandbox.connect(sleeper.sandboxId, { timeoutMs: 90_000 });
  assert.equal((await back.commands.run("echo back")).stdout, "back\n");
  assert.ok((await back.getInfo()).endAt.getTime() < Date.now() + 120_000);
  // A shell that writes without end, and without a line, does not fill the memory of the panel.
  await back.commands.run("printf '#!/bin/busybox ash\nwhile true; do printf 0123456789abcdef; done\n' >/tmp/s; chmod +x /tmp/s; rm /bin/sh; mv /tmp/s /bin/sh");
  await assert.rejects(back.commands.run("true"), /without end/);
} finally {
  await sleeper.kill();
}
console.log("the TypeScript SDK of E2B works");
