# @norix/sdk (TypeScript SDK)

Run code apart from the rest, in a [sandbox](../../docs/user/sandboxes.md) of your Norix. It uses `fetch` and nothing else: Node 22, Bun, Deno or a browser.

> Experimental: its functions may change without notice. It is not on npm: build it from a copy of the repository.

```bash
cd sdk/typescript && bun install && bun run build
```

```ts
import { NorixClient, NorixError } from "@norix/sdk";

const client = new NorixClient({ baseUrl: "https://panel.example.com", token: process.env.NORIX_TOKEN });
const box = await client.createSandbox({ projectId: "<project-id>", template: "node", egressAllow: ["registry.npmjs.org:443"] });
try {
  await box.write("/root/main.js", "console.log(6 * 7)");
  const { stdout, exitCode } = await box.run("node /root/main.js");

  // The output while it runs. The last one is how it ended.
  for await (const part of box.stream("npm install left-pad", { timeoutSeconds: 300 })) console.log(part);

  const out = await (await box.read("/root/out.csv")).text();
  console.log(await box.expose(8000)); // Its address and its token.
} finally {
  await box.destroy();
}
```

`run` gives a text to the shell; with a list, `box.run(["ls", "-l"])`, there is no shell. A command that ends badly is not an exception: look at `exitCode`. When Norix cannot do something, it throws a `NorixError` with a `reason` that does not change, such as `ISOLATION` or `NOT_RUNNING`.

What takes time to prepare, once:

```ts
await client.buildTemplate({ projectId, name: "tools", base: "node", steps: ["npm install -g typescript"] });
const box = await client.createSandbox({
  projectId, template: "tools", volumes: [{ volume: "data", path: "/data" }],
  credentials: [{ host: "api.example.com", value: "Bearer …" }],
});
const server = await box.startProcess("node server.js"); // In the background: follow() and signal().
const copy = await box.snapshot("ready");                // createSandbox({ projectId, snapshotId: copy.id })
const tries = await box.fork(3);                         // In a micro-VM, with their programs where they are.
await box.pause();
await box.resume();
```

For the rest, `client.sandboxApi("ListSandboxUsage", { projectId })` calls any method of the [reference](../../docs/reference/sandbox-api.md).

Also `stop`, `start`, `extend`, `setEgress`, `files`, `makeDir`, `remove`, `closePort`, `terminal`, and `client.listSandboxes()` and `client.getSandbox(id)`.

Do not put an access token in a page that other people open: it can do in the panel the same as you.

Tests: `bun run check`.
