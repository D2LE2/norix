# Wasm runtime (#47)

> **Experimental.** Do not run code that you do not trust: a function can open connections to its server and to your network.

Register Wasm functions in the dashboard (**Wasm functions**). The panel ships a `DesiredWasmPlan` on check-ins; agents materialize `.wasm` artifacts and run them under **Wasmtime** with fuel + memory limits.

## Materialization

| `image_ref` | Behavior |
|---|---|
| Local path / `http(s)://…/*.wasm` | Copy or `curl` |
| OCI ref | `oras pull` → find `.wasm`; else `docker create`+`cp` known paths; else `docker export` scan for `*.wasm` |

Failure to materialize reports `failed` (no silent `.ref` stub).

## Limits & serve

- Fuel: `fuel_limit` (default 1e8)
- Memory: `memory_limit_mb` (default 128)
- Listen: stable `listen_port` in **19000–19999** from function id; hostname `*.wasm.norix.internal` style FQDN

`wasmtime serve` starts by default when available. Opt out: `NORIX_WASM_SERVE=0` on the agent.

**Install Wasmtime on the node**, in the `PATH` of the agent. CI tests version **48.0.9**, which has support for two years ([releases](https://github.com/bytecodealliance/wasmtime/releases)). The image of the agent for Docker does not have it. The function must be a component that answers HTTP (`wasi:http/proxy`): [`examples/hello-wasm`](../../examples/hello-wasm/) is a small one.

## If it stops

The agent looks at the process every few seconds. If it stopped, the agent starts it again at once. If it keeps stopping, it waits 10 seconds, 20, 40… and at most 5 minutes. Meanwhile the function is **Does not answer**, and the log of the agent has the error of Wasmtime. After one minute working, the count starts again.

## States

| State | Meaning |
|---|---|
| Pending | No node has said yet that it has the file |
| Running | `wasmtime` answers visits |
| Does not answer | The node has the file, but `wasmtime` is not installed there, is still starting, or stopped |
| Failed | The node could not get the file |

**Delete** removes the function and its address. With their next plan, the nodes stop its process and delete its file. A node with an agent older than 1.0.0 keeps the process until the agent restarts.

## Edge

Edge plans include upserts for each function’s hostname → `http://<EdgeUpstreamHost>:<listen_port>` so Caddy can route HTTP to the WASI server.

## Tests

```bash
cd agent && cargo test wasm
# With a real Wasmtime, as CI does:
(cd examples/hello-wasm && cargo build --release --target wasm32-wasip2)
cd agent && NORIX_TEST_WASM=$PWD/../examples/hello-wasm/target/wasm32-wasip2/release/hello_wasm.wasm \
  cargo test real_wasmtime -- --ignored
cd control-plane && go test ./internal/db/ -run Wasm -count=1
```
