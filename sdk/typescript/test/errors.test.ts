import { afterAll, expect, test } from "bun:test";
import { NorixClient, REASONS, Sandbox } from "../src/index.ts";

let answer = () => new Response("");
const server = Bun.serve({ port: 0, fetch: () => answer() });
afterAll(() => server.stop(true));
const client = new NorixClient({ baseUrl: `http://127.0.0.1:${server.port}/`, token: "t" });
const box = new Sandbox(client, { id: "1", name: "a", state: "SANDBOX_STATE_RUNNING" });

const frame = (end: number, message: object) => {
  const data = new TextEncoder().encode(JSON.stringify(message));
  return new Uint8Array([end, 0, 0, data.length >> 8, data.length & 255, ...data]);
};

test("the reason of an error", async () => {
  const details = [{ type: "v1.SandboxError", value: "CAU" }];
  answer = () => Response.json({ code: "failed_precondition", message: "no gVisor", details }, { status: 400 });
  expect(client.createSandbox({ projectId: "p" })).rejects.toMatchObject({ message: "no gVisor", code: "failed_precondition", reason: "ISOLATION" });
  await Bun.sleep(20);
  answer = () => new Response("<html>", { status: 502 });
  expect(client.listProjects()).rejects.toThrow("HTTP 502");
  await Bun.sleep(20);
});

test("a command that is cut is not a success", async () => {
  answer = () => new Response(frame(0, { stdout: "aGk=" }));
  await expect(box.run("x")).rejects.toThrow("before the command ended");
  answer = () => new Response(frame(2, { error: { message: "the node left" } }));
  await expect(box.run("x")).rejects.toThrow("the node left");
  answer = () => new Response(new Blob([frame(0, { stdout: "w7E=" }), frame(0, { exit: {} }), frame(2, {})]));
  expect(await box.run("x")).toEqual({ exitCode: 0, timedOut: false, stdout: "ñ", stderr: "" });
});

test("the reasons are the ones of the API", async () => {
  const proto = await Bun.file(new URL("../../../proto/v1/sandbox.proto", import.meta.url)).text();
  const names = [...proto.matchAll(/SANDBOX_ERROR_REASON_(\w+) = (\d+);/g)].slice(1);
  expect(names.map(([, , number]) => REASONS[Number(number)])).toEqual(names.map(([, name]) => name!));
});
