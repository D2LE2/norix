# API of the sandboxes

<!-- Made by scripts/sandbox-api-doc.py from proto/v1/sandbox.proto. Do not edit it here. -->

Each method is a `POST` with JSON to `/api/v1.SandboxService/<method>`. In JSON the names are like `ttlSeconds`, the `int64` are text and the `bytes` are base64. How to use it: [Sandboxes](../user/sandboxes.md).

## Methods

### ListSandboxes

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `sandboxes` | `repeated Sandbox` |  |
| `available` | `bool` | A node or the server of the panel can start one now (#307). |

### CreateSandbox

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |
| `name` | `string` |  |
| `template` | `string` |  |
| `ttl_seconds` | `int32` |  |
| `cpu` | `int32` |  |
| `memory_mb` | `int32` |  |
| `egress_mode` | `string` |  |
| `isolation` | `string` |  |
| `idle_timeout_seconds` | `int32` |  |
| `egress_allow` | `repeated string` |  |
| `env` | `map<string, string>` |  |
| `secrets` | `map<string, string>` | Only for this sandbox: not in its image, its description or its logs. |
| `disk_mb` | `int32` |  |
| `agent` | `string` | The id of one of ListSandboxAgents, instead of a template. It needs the key of a model in `secrets`. |
| `identity_audience` | `string` | For whom its token is, such as sts.amazonaws.com (#491). Empty: it has no token. |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |

### DestroySandbox

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### ExecSandbox

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `command` | `repeated string` |  |
| `timeout_seconds` | `int32` | Soft cap for a single exec (default 60s, max 600s). |

**You get**

| Field | Type | |
|---|---|---|
| `output` | `string` |  |
| `exit_code` | `int32` |  |
| `runtime` | `string` | Which isolation ran the command: container, gvisor or microvm. |

### RunSandbox

**You send**

RunSandbox is the one-shot CLI path: create → exec → destroy.

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |
| `name` | `string` |  |
| `template` | `string` |  |
| `ttl_seconds` | `int32` |  |
| `cpu` | `int32` |  |
| `memory_mb` | `int32` |  |
| `egress_mode` | `string` |  |
| `command` | `repeated string` |  |
| `timeout_seconds` | `int32` |  |
| `prefer_microvm` | `bool` | A micro-VM is always the first choice. With this, the output says when no node had one. |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |
| `output` | `string` |  |
| `exit_code` | `int32` |  |
| `runtime` | `string` |  |

### GetSandbox

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |
| `ports_available` | `bool` | The panel has a domain for the ports of the sandboxes. |

### GetSandboxPlace

**You send**

Where a sandbox would start now, before creating it. When none can take it, the error says why.

| Field | Type | |
|---|---|---|
| `memory_mb` | `int32` | 0: what a sandbox, or that agent, has when nobody asks for more. |
| `network` | `bool` | It needs to reach something. |
| `agent` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `node_name` | `string` | Empty: the server of the panel, where only commands work. |
| `tier` | `string` | container, gvisor or microvm. |

### StartSandbox

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |

### StopSandbox

**You send**

Its files stay, and its programs end.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |

### ExtendSandbox

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `ttl_seconds` | `int32` | From now. |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |

### SetSandboxEgress

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `egress_mode` | `string` |  |
| `egress_allow` | `repeated string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |

### StreamExecSandbox

**You send**

The output of a command while it runs.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `command` | `repeated string` |  |
| `env` | `map<string, string>` |  |
| `cwd` | `string` |  |
| `stdin` | `bytes` | At most 1 MiB. For more, write a file. |
| `timeout_seconds` | `int32` | 0: until the command ends. |

**You get**, many times

| Field | Type | |
|---|---|---|
| `stdout` | `bytes` |  |
| `stderr` | `bytes` |  |
| `exit` | `SandboxExit` |  |

### StartSandboxProcess

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `command` | `repeated string` |  |
| `env` | `map<string, string>` |  |
| `cwd` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `process` | `SandboxProcess` |  |

### ListSandboxProcesses

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `processes` | `repeated SandboxProcess` |  |

### FollowSandboxProcess

**You send**

Its output and its errors, together and in their order, as a file with the log of a service.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `process_id` | `string` |  |
| `from` | `int64` | From this byte of its output. To go on after a cut: what came until then. |
| `no_wait` | `bool` | Do not wait for more. |

**You get**, many times

| Field | Type | |
|---|---|---|
| `at` | `int64` | Where the output that follows is. It is more than `from` when the oldest part is lost. |
| `output` | `bytes` |  |
| `exit` | `SandboxExit` |  |

### SignalSandboxProcess

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `process_id` | `string` |  |
| `signal` | `string` | TERM (when it is empty), INT, HUP, QUIT, USR1, USR2 or KILL. |

**You get**

Nothing.

### ListSandboxFiles

**You send**

The contents go in HTTP: GET and PUT /api/sandboxes/{id}/files?path=…

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `path` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `files` | `repeated SandboxFile` |  |
| `cut` | `bool` | There are more, and they are not here. |

### StatSandboxFile

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `path` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `file` | `SandboxFile` |  |

### MakeSandboxDir

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `path` | `string` |  |

**You get**

Nothing.

### DeleteSandboxFile

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `path` | `string` |  |
| `recursive` | `bool` | Needed for a directory with something in it. |

**You get**

Nothing.

### ExposeSandboxPort

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `port` | `int32` |  |
| `access` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `port` | `SandboxPort` |  |

### CloseSandboxPort

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `port` | `int32` |  |

**You get**

Nothing.

### ListSandboxAgents

**You send**

Nothing.

**You get**

| Field | Type | |
|---|---|---|
| `agents` | `repeated SandboxAgent` |  |

### SnapshotSandbox

**You send**

Planned for 1.3.0: until then it answers "unimplemented".

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `name` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `snapshot_id` | `string` |  |

## Types

### Sandbox

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `name` | `string` |  |
| `template` | `string` |  |
| `status` | `string` |  |
| `ttl_seconds` | `int32` |  |
| `cpu` | `int32` |  |
| `memory_mb` | `int32` |  |
| `egress_mode` | `string` |  |
| `expires_at` | `int64` |  |
| `pool_ready` | `bool` |  |
| `state` | `SandboxState` | The state of the sandbox (#386). `status` keeps the words of 1.0.0. |
| `state_message` | `string` | Why it failed, for a person. |
| `isolation` | `string` | What was asked: best-available, require-gvisor, require-microvm or allow-container. |
| `tier` | `string` | What it has: container, gvisor or microvm. Empty until it has a node. |
| `node_id` | `string` |  |
| `node_name` | `string` |  |
| `idle_timeout_seconds` | `int32` | It stops after this time without a command, a file or a visit. 0: never. |
| `last_active_at` | `int64` |  |
| `created_at` | `int64` |  |
| `egress_allow` | `repeated string` | Addresses that the sandbox can reach with egress_mode "restricted": example.com, *.example.com, 203.0.113.0/24, and with a port after ":". |
| `ports` | `repeated SandboxPort` |  |
| `disk_mb` | `int32` |  |
| `secret_names` | `repeated string` | Names of its secrets. The values never come back. |
| `agent` | `string` | The coding agent that opens in its terminal, or empty. |
| `identity_audience` | `string` |  |
| `identity_subject` | `string` | Who it is, in the policies of a cloud. |
| `agent_pending` | `bool` | It is not installed yet: the first terminal does it. |

### SandboxState

| Value | |
|---|---|
| `SANDBOX_STATE_UNSPECIFIED` |  |
| `SANDBOX_STATE_CREATING` |  |
| `SANDBOX_STATE_RUNNING` |  |
| `SANDBOX_STATE_PAUSED` | Reserved for the versions with snapshots. |
| `SANDBOX_STATE_STOPPING` |  |
| `SANDBOX_STATE_STOPPED` |  |
| `SANDBOX_STATE_FAILED` |  |
| `SANDBOX_STATE_EXPIRED` |  |
| `SANDBOX_STATE_DELETED` |  |

### SandboxPort

| Field | Type | |
|---|---|---|
| `port` | `int32` |  |
| `access` | `string` | public: everybody with the address. token: also needs its token. private: a session of the panel. |
| `url` | `string` |  |
| `token` | `string` | Only in the answer of ExposeSandboxPort, for "token". |

### SandboxError

SandboxError goes with the errors of this service, for a program that has to decide what to do.

| Field | Type | |
|---|---|---|
| `reason` | `SandboxErrorReason` |  |

### SandboxErrorReason

| Value | |
|---|---|
| `SANDBOX_ERROR_REASON_UNSPECIFIED` |  |
| `SANDBOX_ERROR_REASON_INVALID` |  |
| `SANDBOX_ERROR_REASON_NOT_FOUND` |  |
| `SANDBOX_ERROR_REASON_QUOTA` |  |
| `SANDBOX_ERROR_REASON_NO_NODE` | No node can take it now: not connected, paused or full. |
| `SANDBOX_ERROR_REASON_ISOLATION` | No node has the isolation that was asked. It is never lowered in silence. |
| `SANDBOX_ERROR_REASON_NODE_OFFLINE` |  |
| `SANDBOX_ERROR_REASON_NOT_RUNNING` | It is stopped, expired or failed. |
| `SANDBOX_ERROR_REASON_FILE` |  |
| `SANDBOX_ERROR_REASON_UNSUPPORTED` |  |
| `SANDBOX_ERROR_REASON_START` | The node could not start it. The message says why. |

### SandboxAgent

A program that writes code with a model. It runs commands without asking, and here it can only reach its model.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `name` | `string` |  |
| `version` | `string` |  |
| `license` | `string` |  |
| `website` | `string` |  |
| `about` | `map<string, string>` | By language: en and es. |
| `providers` | `repeated SandboxAgentProvider` | The secret with the key of the model: one of them. |

### SandboxAgentProvider

| Field | Type | |
|---|---|---|
| `name` | `string` |  |
| `secret` | `string` |  |
| `egress_allow` | `repeated string` |  |

### SandboxExit

| Field | Type | |
|---|---|---|
| `code` | `int32` |  |
| `timed_out` | `bool` | It passed timeout_seconds. |

### SandboxProcess

A program that goes on when nobody looks (#394). It ends with its sandbox.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `command` | `repeated string` |  |
| `running` | `bool` |  |
| `exit_code` | `int32` | When it ended. |
| `started_at` | `int64` |  |
| `output_bytes` | `int64` | What it wrote since its start. The last 128 KiB can be read. |

### SandboxFile

| Field | Type | |
|---|---|---|
| `path` | `string` |  |
| `directory` | `bool` |  |
| `size_bytes` | `int64` |  |
| `modified_at` | `int64` |  |
| `mode` | `uint32` |  |
| `link` | `string` | Where a symbolic link goes. Only in StatSandboxFile. |
