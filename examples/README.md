# Norix example apps

| Example | Build path | Port |
|---|---|---|
| [`hello-go`](./hello-go/) | Dockerfile (classic git deploy) | 8080 |
| [`hello-go-railpack`](./hello-go-railpack/) | **Railpack** (no Dockerfile) | 8080 |
| [`hello-node`](./hello-node/) | **Railpack** | 8080 |
| [`hello-python`](./hello-python/) | **Railpack** | 8080 |
| [`hello-static`](./hello-static/) | **Railpack** | 80 / framework default |
| [`hello-wasm`](./hello-wasm/) | **Wasm** function (experimental): `cargo build --release --target wasm32-wasip2` | chosen by Norix |
| [`compose-multi-service`](./compose-multi-service/) | **Compose** (`docker-compose.yml`): `db` + `api` internal, `web` public | 8081 → 80 |

Sandboxes (Beta):

| Example | What it is |
|---|---|
| [`sandbox-agent-demo`](./sandbox-agent-demo/agent.py) | An assistant that writes code, runs its tests, corrects it and starts a server. [Guide](../docs/user/sandbox-agent-demo.md) |
| [`sandbox-templates`](./sandbox-templates/) | Templates with Python, Node and Rust, ready to build |
| [`agents`](./agents/) | Agents of the Claude Agent SDK, the OpenAI Agents SDK and LangGraph, with their commands in a sandbox. [Guide](../docs/user/agent-frameworks.md) |

The compose example is a Norix **compose stack**, not a single workload. See its [README](./compose-multi-service/README.md) for the variables and public services it needs. CI starts it with `docker compose up --wait` and checks that `api` reaches `db` (#35).

Railpack examples have **no** Dockerfile. Point **Build & deploy from git** at the folder (or a fork) and leave Dockerfile path as `Dockerfile` — Norix falls back to Railpack when markers like `package.json` / `go.mod` / `requirements.txt` / `index.html` are present. Requires `railpack` + BuildKit on the builder node ([docs](../docs/user/deploying.md#railpack-no-dockerfile)).
