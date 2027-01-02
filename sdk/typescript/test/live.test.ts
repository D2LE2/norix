// Against a real panel: test/smoke/sandboxes.sh runs it.
import { expect, test } from "bun:test";
import { NorixClient, type Exit, type Output } from "../src/index.ts";

const project = process.env.NORIX_SANDBOX_PROJECT ?? "";

test.skipIf(!project)(
  "a sandbox from start to end",
  async () => {
    const client = new NorixClient({ baseUrl: process.env.NORIX_API!, token: process.env.NORIX_TOKEN });
    const box = await client.createSandbox({ projectId: project, memoryMb: 128, env: { COLOR: "blue" }, secrets: { KEY: "hidden" } });
    try {
      expect([box.state, box.data.secretNames]).toEqual(["running", ["KEY"]]);
      expect(await box.run('echo "$COLOR $KEY"; cat; echo bad >&2; exit 3', { stdin: "ñ" })).toEqual({
        exitCode: 3,
        timedOut: false,
        stdout: "blue hidden\nñ",
        stderr: "bad\n",
      });
      expect((await box.run(["sleep", "100"], { timeoutSeconds: 1 })).timedOut).toBe(true);
      const parts: (Output | Exit)[] = [];
      for await (const part of box.stream("echo one; sleep 1; echo two")) parts.push(part);
      expect(parts.map((part) => ("data" in part ? new TextDecoder().decode(part.data) : part.exitCode))).toEqual(["one\n", "two\n", 0]);

      const big = crypto.getRandomValues(new Uint8Array(65536));
      await box.write("/root/a b/big", new Blob(Array<Uint8Array<ArrayBuffer>>(100).fill(big)));
      const back = new Uint8Array(await (await box.read("/root/a b/big")).arrayBuffer());
      expect(back.length).toBe(6553600);
      expect(back.subarray(-65536)).toEqual(big);
      await box.write("/root/run.sh", "echo hi", "755");
      const [file] = (await box.files()).filter((item) => !item.directory);
      expect(file).toMatchObject({ path: "/root/run.sh", size: 7, mode: 0o755 });
      await box.makeDir("/root/new");
      await box.remove("/root/a b", true);

      const said = await new Promise<string>((resolve, reject) => {
        const terminal = box.terminal();
        let [text, sent] = ["", false];
        terminal.onopen = () => terminal.send(JSON.stringify({ columns: 90, rows: 20 }));
        terminal.onerror = () => reject(new Error("the terminal did not open"));
        terminal.onmessage = ({ data }) => {
          if (typeof data === "string") resolve(text + data);
          else if ((text += new TextDecoder().decode(data)).includes("#") && !sent) {
            sent = true;
            terminal.send(new TextEncoder().encode("stty size; exit 5\n"));
          }
        };
      });
      expect(said).toContain("20 90");
      expect(said).toEndWith('{"exit":5}');

      expect((await box.stop()).state).toBe("stopped");
      expect(box.run("true")).rejects.toMatchObject({ reason: "NOT_RUNNING" });
      expect((await box.start()).state).toBe("running");
      expect((await box.run("ls /root")).stdout).toBe("new\nrun.sh\n");
      await box.extend(600);
      await box.setEgress(["example.com:443"]);
      expect((await box.expose(8000)).token).toBeTruthy();
      await box.closePort(8000);
      expect((await client.listSandboxes(project)).map((item) => item.id)).toContain(box.id);
      expect(box.read("/no")).rejects.toThrow("does not exist");
      const program = await box.startProcess("echo before; sleep 1; echo after; exit 3");
      expect((await box.processes()).map((it) => it.id)).toContain(program.id);
      let [wrote, code] = ["", -1];
      for await (const part of program.follow()) typeof part === "number" ? (code = part) : (wrote += new TextDecoder().decode(part));
      expect([wrote, code]).toEqual(["before\nafter\n", 3]);

      const copy = await box.snapshot(`ts-${Date.now()}`);
      const other = await client.createSandbox({ projectId: project, snapshotId: copy.id });
      expect((await other.run("cat /root/run.sh")).stdout).toBe((await box.run("cat /root/run.sh")).stdout);
      await other.destroy();
      await client.deleteSnapshot(copy.id);
      const [twin] = await box.fork(1, { filesOnly: true });
      expect((await twin!.run("ls /root")).stdout).toContain("run.sh");
      await twin!.destroy();
      const broken = box.step("break it", async () => {
        await box.run("rm -rf /root/run.sh");
        throw new Error("it went wrong");
      }, { undoOnError: true });
      await expect(broken).rejects.toThrow("it went wrong");
      expect((await box.run("ls /root")).stdout).toContain("run.sh");
      expect((await box.checkpoints()).map((it) => it.label)).toEqual(["break it"]);
      if (box.data.tier === "microvm") {
        expect((await box.pause()).state).toBe("paused");
        expect((await box.resume()).state).toBe("running");
      }
    } finally {
      await box.destroy();
    }
    expect((await client.getSandbox(box.id)).state).toBe("deleted");
    const lab = await client.createSandbox({ projectId: project, template: "node" });
    await lab.runCode("const x = [{ a: 1 }]", { language: "javascript" });
    const ran = await lab.runCode("x", { language: "javascript" });
    expect(ran.outputs[0]!.table!.columns).toEqual(["a"]);
    expect((await lab.runCode("null.y", { language: "javascript" })).error!.name).toBe("TypeError");
    await lab.destroy();
    const batch = await client.batch({ sandbox: { projectId: project }, command: ["sh", "-c", "cat; echo \" $NORIX_ITEM\"; mkdir /root/out"], items: [{ input: "a", name: "one" }, { input: "b" }], artifacts: ["/root/out"] });
    const runs = await batch.wait();
    expect(runs.map((run) => [run.state, run.stdout])).toEqual([["succeeded", "a one\n"], ["succeeded", "b 2\n"]]);
    expect((await new Response(await batch.artifacts(runs[0]!)).bytes()).slice(0, 2)).toEqual(new Uint8Array([0x1f, 0x8b]));
    await batch.delete();
    // A node with micro-VMs has what this one asks for.
    if (box.data.tier !== "microvm") expect(client.createSandbox({ projectId: project, isolation: "require-microvm" })).rejects.toMatchObject({ code: "failed_precondition", reason: "ISOLATION" });
  },
  90_000,
);
