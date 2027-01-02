# MCP servers in a sandbox

**Español:** [es/hosted-mcp-servers.md](./es/hosted-mcp-servers.md)

An MCP server gives tools to an assistant: read files, open web pages. Many of them are programs of other people, with your data at hand. Norix runs them in a [sandbox](./sandboxes.md), where they only reach what you allow, and gives you an address with a token.

It is **Beta**. Its page in the panel comes later; now it is in the CLI and the API. It is not the server of Norix itself, which [manages your apps](./mcp.md).

## Start one

```bash
norix sandbox kit ls
norix sandbox kit prepare mcp-files --project PROJECT_ID      # once in each project
norix sandbox create --project PROJECT_ID --name notes --template mcp-files --ttl 86400
norix sandbox kit open --id notes
```

The last command prints the address and the token. In your assistant, add a server with transport **HTTP** (streamable), that address, and the header `Authorization: Bearer TOKEN`. For example:

```bash
claude mcp add --transport http notes ADDRESS --header "Authorization: Bearer TOKEN"
```

| Kit | Its tools |
|---|---|
| `mcp-files` | Read and write the files of `/root/files` of the sandbox |
| `mcp-fetch` | Read web pages as text. Allow each site: `--allow docs.python.org` |
| `mcp-memory` | Write what the assistant has to remember, while the sandbox lives |

They are the ones of the [project of MCP](https://github.com/modelcontextprotocol/servers), with a fixed version, and your server downloads them from npm or PyPI.

## One of yours, or of another person

Most of them are a command that speaks by its standard input. Put it in a template, and say which one it is:

```bash
norix sandbox kit prepare mcp-files --project PROJECT_ID --name mcp-weather --run "npm install -g some-weather-server@1.2.3"
norix sandbox create --project PROJECT_ID --name weather --template mcp-weather \
  --env NORIX_MCP_COMMAND=some-weather-server --allow api.weather.example --secret WEATHER_KEY
```

`mcp-files` has Node, and `mcp-fetch` has Python and `pip`. Write a version and not `latest`, so nobody changes the program without you knowing.

If it only needs its key to call an address, do not give it the key: with `--credential`, [the node adds it](./sandboxes.md#keys-that-the-sandbox-never-has) and the program never sees it.

## Who can use it

- Without the token, or with another one, it answers `401`. `kit open` again makes a new one, and the one before stops working. `norix sandbox kit close --id notes` leaves none.
- The token is only for that server: it does not open the panel nor the rest of the sandbox.
- A web page cannot call it, and what it answers never opens as a page.
- What the server says is from a program that nobody reviewed. An assistant should take it as data, and ask you before something that matters.

## How long it lives

As its sandbox: an hour if you do not say it, and at most 7 days. `norix sandbox extend` gives it more. Put it in the [session](./sandboxes.md#sandboxes-that-work-together) of an agent with `--in`, and it ends with it; the other sandboxes of the session reach it at `http://NAME.session:8000/mcp`, without a token.

With `--idle 900` it stops when nobody uses it, and then it has to be started by hand.

In the API: `ListSandboxKits`, `kit` in `BuildSandboxTemplate`, `OpenSandboxKit` and `CloseSandboxKit` ([reference](../reference/sandbox-api.md)). Who runs the panel can add kits in `NORIX_SANDBOX_KITS_DIR`, a folder of files like [the ones of Norix](https://github.com/D2LE2/norix/tree/main/control-plane/internal/sandboxkits/kits).

It was tried in CI with the real servers and a client that follows the specification, and not with each assistant.
