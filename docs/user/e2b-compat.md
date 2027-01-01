# Use the SDK of E2B with Norix

**Maturity: Experimental.** It is off until you turn it on.

If you have a program that uses the official SDK of [E2B](https://e2b.dev), you can point it at Norix and keep its code. Norix answers the part of the protocol of E2B that is in the table below, and it creates [sandboxes](sandboxes.md) like the others: with the same limits, policies, history and node. For a new program, use the [SDKs of Norix](sandboxes.md): they have everything.

## Turn it on

1. Add `NORIX_E2B=1` to the `.env` of the panel and start it again.
2. Create a [personal access token](./access.md#personal-access-tokens) that can write.
3. Copy the id of a project: it is in the address of its page.
4. Set these variables where your program runs. The two addresses are the same.

```bash
export E2B_API_KEY="norix_pat_..."
export E2B_API_URL="https://panel.example.com/e2b/<project>"
export E2B_SANDBOX_URL="https://panel.example.com/e2b/<project>"
```

```ts
import { Sandbox } from "e2b";

const box = await Sandbox.create();
console.log((await box.commands.run("echo hello")).stdout);
await box.kill();
```

## What works

Tested in CI with the packages `e2b` 2.68.0 for TypeScript and 2.68.1 for Python, as they are published.

| In E2B | In Norix |
|---|---|
| `Sandbox.create` with a template, `timeoutMs`, `envs`, `cpuCount`, `memoryMB`, `allowInternetAccess` | Yes. The template `base` is `blank`; the others are the ones of Norix, such as `python`, or [yours](sandboxes.md) |
| `Sandbox.connect`, `getInfo`, `list` (also by state), `isRunning`, `setTimeout`, `kill` | Yes |
| `pause` and `connect` after it | Yes. With its programs, only in a micro-VM; in the others, with `mode: "filesystem"`. A paused one stays for 7 days at most, and `connect` gives it the time that you say |
| `commands.run`, also in the background, with `cwd`, `envs`, `timeoutMs`, `onStdout`, `onStderr` | Yes |
| `commands.kill` | Yes |
| `files.read`, `write`, `list`, `makeDir`, `rename`, `remove`, `exists`, `getInfo` | Yes. The owner and the group of a file are empty |
| `getHost(port)` | The address is right if the panel has `NORIX_SANDBOX_DOMAIN`, but Norix never opens a port alone: open it first with `norix sandbox ports --id <sandbox> --open 3000 --access public` |
| `metadata`, `network`, `lifecycle`, `volumeMounts`, `mcp`, `iam`, secrets | No |
| `commands.list`, `commands.connect`, `sendStdin`, `pty`, `files.watchDir`, metadata of a file | No |
| Snapshots, `fork`, metrics, volumes and templates with the SDK of E2B | No: use the [CLI or the SDKs of Norix](sandboxes.md) |
| Browser, desktop and code interpreter | No |

What is not here fails with the error `501` and a message. It never looks as if it had worked.

## What is different

- **The programs run as `root`**, and a path that does not start with `/` begins in `/root`. Another user is refused.
- **A program in the background ends when your program goes away.** In E2B it goes on. For that, use `norix sandbox exec --background`.
- **The network is open**, as in E2B, unless you say `allowInternetAccess: false`. A sandbox that you create with Norix itself starts with it closed. If your organization has a [policy](sandboxes.md) for the network, it also counts here.
- **The key can do what its owner can do in Norix**, not only sandboxes. Keep it as a password.
- A sandbox lives 5 minutes if you do not say another time, and at most 7 days.
