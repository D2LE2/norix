# AI assistants (MCP)

An assistant such as Claude Code can see your apps and manage them: "which apps are down?", "show me the logs of shop" or "scale shop to 2 replicas". The [MCP](https://modelcontextprotocol.io/) server is part of the panel: there is nothing to install (#603).

## Connect an assistant

1. Open **AI assistants** and select **Connect an assistant**.
2. Choose what it can do. **Only look** is the best way to start.
3. Copy what the panel gives you. The key is shown once.

Until you connect the first one, `/mcp` refuses everything. A personal token or your session do not open it, and the key of an assistant works for nothing else.

| Assistant | Where to paste it |
|---|---|
| Claude Code | In your terminal: `claude mcp add --transport http norix https://panel.example.com/mcp --header "Authorization: Bearer norix_pat_…"` |
| Cursor | Choose **Another MCP client** and paste the text in `~/.cursor/mcp.json` |
| Claude Desktop | **Settings → Connectors → Add custom connector**, with the address `https://panel.example.com/mcp` and the key as "Authorization: Bearer". The connection comes from the cloud of Anthropic: the panel must be on the internet, with HTTPS and on port 443. If it is not, use [`norix-mcp`](#on-your-computer-norix-mcp) |

We tested Claude Code. The other two follow their documentation.

## What to ask

Below the list of assistants, the same page has questions that are ready to copy, with the names of your apps. Examples:

| To look | To change something |
|---|---|
| Which app uses the most memory? | Deploy shop again |
| Is there something that does not work? | Run shop with 3 replicas |
| Why does shop fail? | Go back to the previous version of shop |
| Show me the last logs of shop | Stop shop when nobody visits it |
| Do all my servers answer? | |

A question that makes no sense is not there: for example, to go back when there is no previous version. The ones of the right need an assistant that can **Look and change**.

## What it can do

| Tool | What it does | Only look |
|---|---|---|
| `norix_list` | Apps, Compose apps and databases, with their status, their error, and the processor and memory that each one uses now | Yes |
| `norix_servers` | The servers, and if they answer | Yes |
| `norix_status` | The status of one app, and what it uses now | Yes |
| `norix_logs` | The last lines of the logs | Yes |
| `norix_deploy` | Deploy an app; one from Git is built again | No |
| `norix_create` | Create an app from an image | No |
| `norix_rollback` | Put back the previous version | No |
| `norix_scale` | Change the replicas | No |
| `norix_idle` | Stop an app [when nobody visits it](./idle-apps.md), or leave it always on | No |
| `norix_sandboxes` | The [sandboxes](./sandboxes.md) and how they are | Yes |
| `norix_models` | The [models](./sandbox-models.md) that a sandbox can use, what they used this month and their budgets | Yes |
| `norix_sandbox_create`, `norix_sandbox_delete` | Create a sandbox, without internet unless you allow an address, and delete it. It can have one of those models | No |
| `norix_sandbox_run` | Run a command in a sandbox | No |
| `norix_sandbox_code` | Run Python or JavaScript [that keeps its variables](./sandboxes.md#run-code-as-a-notebook), and see its charts | No |
| `norix_sandbox_read`, `norix_sandbox_write` | Read and write its files | No |
| `norix_sandbox_session`, `norix_sandbox_session_end` | Start and end a group of [sandboxes that work together](./sandboxes.md#sandboxes-that-work-together) | No |
| `norix_sandbox_batch`, `norix_sandbox_batch_results`, `norix_sandbox_batch_cancel` | Run a command [for many inputs](./sandbox-batches.md), each one in its sandbox | No |
| `norix_sandbox_screen`, `norix_sandbox_input` | See and use [the browser or the desktop](./sandbox-browser.md) of a sandbox | No |
| `norix_sandbox_diff`, `norix_sandbox_pull_request` | See what a sandbox changed in [its repository](./sandbox-git.md), and open a pull request | No |
| `norix_sandbox_checkpoint` | Save a sandbox as it is, to [go back to it](./sandboxes.md#go-back-to-where-it-was) | No |
| `norix_sandbox_checkpoints` | What was saved of a sandbox | Yes |
| `norix_sandbox_undo` | Send a sandbox back to a checkpoint | No |

The assistant uses the names that you see in the panel. If a name is in several places, it does nothing and asks which one.

## Security

- An assistant can never do more than you. To change something, your account must be an owner or an admin.
- No tool shows the value of a variable. Logs do reach the model: do not write secrets in them.
- Logs can have text that other people wrote. With **Look and change**, review each action before you accept it in your assistant.
- Each change is in the audit with the name of the assistant (`assistant.scale`, `assistant.deploy`…), also if it fails.
- A command that an assistant runs in a sandbox cannot reach your apps or your servers, only what you allow. What it prints does reach the model.
- Use HTTPS for the panel: without it, the key travels without encryption.
- **Disconnect** ends the access at once. Each assistant can make 120 requests in a minute.

## On your computer: `norix-mcp`

For clients that only accept local programs. Download it from the releases (`norix-mcp-linux-amd64` or `arm64`). It uses a **personal token** from **Team & access → My account**, not the key of an assistant. It asks for the id of the project and of the app.

| Var | Meaning |
|---|---|
| `NORIX_TOKEN` | PAT (or use `~/.norix/token` from `norix login`) |
| `NORIX_API` / `NORIX_URL` | Panel base URL (default `http://127.0.0.1:8080`) |

```json
{
  "mcpServers": {
    "norix": {
      "command": "/absolute/path/to/norix/mcp/target/release/norix-mcp",
      "env": {
        "NORIX_API": "http://127.0.0.1:8080",
        "NORIX_TOKEN": "norix_pat_…"
      }
    }
  }
}
```

| Tool | Connect RPC |
|---|---|
| `norix_deploy` | `CreateWorkload` + `Deploy`; with `workload_id` and `image`, `UpdateWorkload` + `Deploy` |
| `norix_status` | `ListWorkloads` (filter by id) |
| `norix_logs` | `GetWorkloadLogs` |
| `norix_rollback` | `RollbackWorkload` |
| `norix_scale` | `UpdateWorkload` (`replicaCount`) |

There is **no** env-reveal tool (secrets stay out of the model context).

### Build and test

```bash
cd mcp
cargo test
cargo build --release
```

Spanish: [es/mcp.md](./es/mcp.md).
