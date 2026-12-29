# @norix/sdk (TypeScript SDK)

Minimal client for the Norix control plane, built on `fetch` with no runtime dependencies.

> These SDKs (Go, Python, TypeScript) are minimal, experimental clients. Their API may change without notice.

The package is private (not published to npm). Import it from a checkout, for example through a workspace or a relative path to `sdk/typescript/src/index.ts`.

```ts
import { NorixClient } from "@norix/sdk";

const client = new NorixClient({ baseUrl: "http://127.0.0.1:8080", token: process.env.NORIX_TOKEN });
console.log(await client.health());
console.log(await client.status());
console.log(await client.listProjects());
console.log(await client.listWorkloads("<project-id>"));
console.log(await client.listSandboxes("<project-id>"));
await client.createSandbox({ projectId: "<project-id>", name: "lab", template: "python", ttlSeconds: 1800 });
console.log(await client.queryLogs("", 100));
```

`token` is a personal access token (`norix_pat_…`), sent as `Authorization: Bearer`. API calls use Connect JSON under `/api/`.
