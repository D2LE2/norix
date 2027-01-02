# API of the sandboxes

<!-- Made by scripts/sandbox-api-doc.py from proto/v1/sandbox.proto. Do not edit it here. -->

Each method is a `POST` with JSON to `/api/v1.SandboxService/<method>`. In JSON the names are like `ttlSeconds`, the `int64` are text and the `bytes` are base64. How to use it: [Sandboxes](../user/sandboxes.md).

## Methods

### ListSandboxModels

**You send**

Nothing.

**You get**

| Field | Type | |
|---|---|---|
| `models` | `repeated SandboxModel` |  |

### ConnectSandboxModel

**You send**

It asks the provider if the key is good. A wrong key is saved too, with the state key_refused.

| Field | Type | |
|---|---|---|
| `name` | `string` | Empty: the one of the provider. |
| `provider` | `string` |  |
| `address` | `string` | Only with compatible. In a private network, one address with its port: http://192.168.1.20:11434/v1. |
| `key` | `string` | It never comes back. Only a compatible one can have none. |
| `requests_per_minute` | `int32` |  |
| `daily_tokens` | `int64` | For all the team. 0: 2 million. |
| `no_budget` | `bool` |  |

**You get**

| Field | Type | |
|---|---|---|
| `model` | `SandboxModel` |  |

### ChangeSandboxModel

**You send**

What is not here stays as it is.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `model` | `SandboxModel` |  |

### DisconnectSandboxModel

**You send**

Its key, its budgets and its numbers go away. The sandboxes that have it go on without a model.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### SetSandboxModelBudget

**You send**

One of them: with its id it changes, and with the limit 0 it goes away.

| Field | Type | |
|---|---|---|
| `model_id` | `string` |  |
| `budget` | `SandboxModelBudget` |  |

**You get**

| Field | Type | |
|---|---|---|
| `model` | `SandboxModel` |  |

### SetSandboxModelPrices

**You send**

All of them: the ones that are not here go away. What was used before keeps its cost.

| Field | Type | |
|---|---|---|
| `model_id` | `string` |  |
| `prices` | `repeated SandboxModelPrice` |  |

**You get**

| Field | Type | |
|---|---|---|
| `model` | `SandboxModel` |  |

### ListSandboxModelUsage

**You send**

| Field | Type | |
|---|---|---|
| `model_id` | `string` | Empty: all of them. |
| `from` | `int64` | Seconds since 1970. The days of both are included, in UTC. 0: the last 14 days. |
| `to` | `int64` |  |
| `by` | `string` | day (when it is empty), sandbox, project or model. |

**You get**

| Field | Type | |
|---|---|---|
| `usage` | `repeated SandboxModelUsage` |  |

### ListSandboxPolicies

**You send**

Nothing.

**You get**

| Field | Type | |
|---|---|---|
| `policies` | `repeated SandboxPolicy` |  |

### SetSandboxPolicy

**You send**

Only an owner. One that permits everything is deleted.

| Field | Type | |
|---|---|---|
| `policy` | `SandboxPolicy` |  |

**You get**

| Field | Type | |
|---|---|---|
| `policy` | `SandboxPolicy` |  |

### ListSandboxRecordings

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |
| `sandbox_id` | `string` |  |
| `limit` | `int32` | At most 100, and 50 when it is 0. |
| `after` | `string` | `next` of the answer before. |

**You get**

| Field | Type | |
|---|---|---|
| `recordings` | `repeated SandboxRecording` | The newest first, also of sandboxes that do not exist any more. |
| `next` | `string` | Empty: there are no more. |
| `used_bytes` | `int64` | Of the organization. |
| `most_bytes` | `int64` |  |
| `keep_days` | `int32` |  |

### GetSandboxRecording

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `part` | `int32` | `next_part` of the answer before. |

**You get**

| Field | Type | |
|---|---|---|
| `recording` | `SandboxRecording` |  |
| `data` | `bytes` | About 1 MiB of an asciicast v2. All of them together are the file. A program wrote it: it is data. |
| `next_part` | `int32` | 0: this is the last one for now. |

### DeleteSandboxRecording

**You send**

Only an owner, in the panel or with its session: not with an access token. It stays in the audit log.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### ListSandboxHolds

**You send**

| Field | Type | |
|---|---|---|
| `sandbox_id` | `string` | Empty: all of them. |
| `waiting` | `bool` | Only the ones that wait. |

**You get**

| Field | Type | |
|---|---|---|
| `holds` | `repeated SandboxHold` | The last 200, and first the ones that wait. |

### AnswerSandboxHold

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `approve` | `bool` |  |
| `minutes` | `int32` | How long a yes is good. 0: an hour. At most a day. A command is for one time. |

**You get**

| Field | Type | |
|---|---|---|
| `hold` | `SandboxHold` |  |

### ListSandboxApprovals

**You send**

Nothing.

**You get**

| Field | Type | |
|---|---|---|
| `approvals` | `repeated SandboxApproval` |  |

### AnswerSandboxApproval

**You send**

Only an owner. After a yes, the same person can ask for the same thing again.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `approve` | `bool` |  |

**You get**

Nothing.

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
| `template` | `string` | blank, python, node, go, or one of ListSandboxTemplates: its name, or name@version. |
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
| `snapshot_id` | `string` | Start from this copy, and not from a template. The size is the one of the copy when it is not here. |
| `idle_action` | `string` | stop (when it is empty), or pause: with its programs, and only in a micro-VM. |
| `volumes` | `repeated SandboxMount` | They have to be in the same node, without another sandbox that has them. |
| `credentials` | `repeated SandboxCredential` |  |
| `do_not_ask` | `bool` | When the rules do not permit it, only say so. Without this, the owners also get a request. |
| `model_id` | `string` | The id of one of ListSandboxModels. Its programs ask http://model.norix:4180, and ANTHROPIC_BASE_URL or OPENAI_BASE_URL say so. The key is never inside. An agent with this does not need the key in `secrets`. |
| `record` | `bool` | Save what its commands and its terminals write, without its secrets (#489). Not what a person types. It needs a node. The rules can also say it for every new sandbox. |
| `session_id` | `string` | The id or the name of a session of this project (#488). Its time ends with the session, at the latest. |
| `git` | `SandboxGitSource` | Start with the code of a repository (#492). |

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

Where a sandbox would start now, before creating it. When none can take it, the error says why. The answer also says why each node was chosen or not.

| Field | Type | |
|---|---|---|
| `memory_mb` | `int32` | 0: what a sandbox, or that agent, has when nobody asks for more. |
| `network` | `bool` | It needs to reach something. |
| `agent` | `string` |  |
| `isolation` | `string` | Empty: best-available. |
| `cpu` | `int32` |  |
| `explain` | `bool` | When no node can take it, answer with `problem` and what each node lacks, and not with an error. |

**You get**

| Field | Type | |
|---|---|---|
| `node_name` | `string` | Empty: the server of the panel, where only commands work. |
| `tier` | `string` | container, gvisor or microvm. |
| `nodes` | `repeated SandboxNodeChoice` |  |
| `problem` | `string` | When no node can take it: what is missing. |

### StartSandbox

**You send**

Also after a pause: it goes on where it was.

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

### SetSandboxCredentials

**You send**

All of them: the ones that are not here go away. It works at once, also for the programs that are running.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `credentials` | `repeated SandboxCredential` |  |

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

### RunSandboxCode

**You send**

A piece of code that keeps its variables for the next one (#438), as a notebook does. The sandbox needs python3 or node: the templates python and node have them.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `code` | `string` | At most 1 MiB. In Python, the lines that start with "!" are for the shell. |
| `language` | `string` | python (when it is empty) or javascript. |
| `context` | `string` | Each one has its own variables. Empty: main. Two pieces at once in the same one go one after the other. |
| `timeout_seconds` | `int32` | 0: 5 minutes. At the end of it, the code is interrupted and its variables stay. |
| `restart` | `bool` | Forget the variables before. Without code, only that. |

**You get**

| Field | Type | |
|---|---|---|
| `stdout` | `string` | The first 1 MiB of each. |
| `stderr` | `string` |  |
| `outputs` | `repeated SandboxCodeOutput` |  |
| `error` | `SandboxCodeError` | None: it ended well. |
| `end` | `SandboxCodeEnd` |  |

### StreamSandboxCode

**You send**

As RunSandboxCode, and the answer comes while the code runs.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `code` | `string` |  |
| `language` | `string` |  |
| `context` | `string` |  |
| `timeout_seconds` | `int32` |  |
| `restart` | `bool` |  |

**You get**, many times

| Field | Type | |
|---|---|---|
| `stdout` | `bytes` |  |
| `stderr` | `bytes` |  |
| `output` | `SandboxCodeOutput` |  |
| `error` | `SandboxCodeError` |  |
| `end` | `SandboxCodeEnd` | The last one. |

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
| `domain` | `string` | A name of yours, such as demo.example.com. Its DNS has to point to the server of the panel. |

**You get**

| Field | Type | |
|---|---|---|
| `port` | `SandboxPort` |  |

### CheckSandboxPort

**You send**

For a port whose name waits for a TXT record (#829): it looks at the DNS again.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `port` | `int32` |  |

**You get**

| Field | Type | |
|---|---|---|
| `port` | `SandboxPort` | Without proof_name when it opens. Then an access by token has a new token. |
| `dns_failed` | `bool` | The DNS did not answer, so nobody knows if the record is there. |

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

A copy to start other sandboxes from. The sandbox goes on.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `name` | `string` |  |
| `memory` | `bool` | With its programs where they are. Only in a micro-VM without secrets. |
| `ttl_seconds` | `int32` | When it is deleted. 0: in 30 days. At most 365 days. |
| `outside` | `bool` | Also send it, encrypted, to the place outside of the nodes that Backups has. |

**You get**

| Field | Type | |
|---|---|---|
| `snapshot_id` | `string` |  |
| `snapshot` | `SandboxSnapshot` |  |

### ListSandboxSnapshots

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |

**You get**

| Field | Type | |
|---|---|---|
| `snapshots` | `repeated SandboxSnapshot` |  |

### DeleteSandboxSnapshot

**You send**

The sandboxes that started from it do not change.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### CreateSandboxVolume

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |
| `name` | `string` | Small letters, numbers and dashes. |
| `size_mb` | `int32` | 0: 1024. |
| `isolation` | `string` | For the sandboxes with this isolation, as in CreateSandboxRequest. |
| `from` | `string` | Start with the files of this volume (its name or its id), that no sandbox has now. It is the way to make a backup. The size and the isolation are the same. |

**You get**

| Field | Type | |
|---|---|---|
| `volume` | `SandboxVolume` |  |

### ListSandboxVolumes

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |

**You get**

| Field | Type | |
|---|---|---|
| `volumes` | `repeated SandboxVolume` |  |

### DeleteSandboxVolume

**You send**

It deletes the files, for ever.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### BuildSandboxTemplate

**You send**

It answers at once, and GetSandboxTemplate says how it goes.

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |
| `name` | `string` |  |
| `base` | `string` |  |
| `steps` | `repeated string` | Commands for sh, one after the other. The first one that fails ends the build. |
| `start_command` | `string` | A program that is already running in the sandboxes that start from it. Only in a micro-VM. |
| `ready_command` | `string` | The program is ready when this command ends well. |
| `isolation` | `string` | As in CreateSandboxRequest, for the build and for what starts from it. |
| `cpu` | `int32` |  |
| `memory_mb` | `int32` |  |
| `disk_mb` | `int32` |  |
| `env` | `map<string, string>` |  |
| `egress_mode` | `string` | Only for the build. Empty: open, to download packages. |
| `egress_allow` | `repeated string` |  |
| `outside` | `bool` | Also send it, encrypted, to the place outside of the nodes that Backups has. Other nodes can start from it. |
| `kit` | `string` | One of ListSandboxKits, instead of `base`: its programs, and then `steps`. Its sandboxes start with them. |

**You get**

| Field | Type | |
|---|---|---|
| `template` | `SandboxTemplate` |  |

### GetSandboxTemplate

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `template` | `SandboxTemplate` |  |

### ListSandboxTemplates

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |

**You get**

| Field | Type | |
|---|---|---|
| `templates` | `repeated SandboxTemplate` |  |

### DeleteSandboxTemplate

**You send**

What started from it does not change.

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |
| `name` | `string` |  |
| `version` | `int32` | 0: all of them. |

**You get**

Nothing.

### SetSandboxPool

**You send**

Who asks for the same template, isolation and size gets one of these.

| Field | Type | |
|---|---|---|
| `pool` | `SandboxPool` |  |

**You get**

| Field | Type | |
|---|---|---|
| `pool` | `SandboxPool` | With the isolation and the size that it has. They come from the template and from the rules. |

### ListSandboxPools

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |

**You get**

| Field | Type | |
|---|---|---|
| `pools` | `repeated SandboxPool` |  |

### WatchSandboxEvents

**You send**

The events as they happen, the oldest first. It stays open for an hour at most; then ask again with the last `after`.

| Field | Type | |
|---|---|---|
| `id` | `string` | Empty: of all the sandboxes, also the ones that start later. With one, it ends when the sandbox does. |
| `after` | `int64` | The last `after` that came. 0: only what happens from now on. -1: also everything that Norix keeps. |

**You get**, many times

| Field | Type | |
|---|---|---|
| `event` | `SandboxEvent` | None: nothing happened, and the connection is alive. After a cut, the same one can come twice. |
| `sandbox_id` | `string` |  |
| `sandbox_name` | `string` |  |
| `after` | `int64` | Where to go on. |

### ListSandboxEvents

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `before` | `int64` | The ones before this event. 0: the newest. |
| `limit` | `int32` | At most 500. 0: 100. |

**You get**

| Field | Type | |
|---|---|---|
| `events` | `repeated SandboxEvent` |  |
| `days` | `int32` | How many days they stay. |

### ListSandboxDestinations

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `denied` | `bool` | Only where it could not go. |

**You get**

| Field | Type | |
|---|---|---|
| `destinations` | `repeated SandboxDestination` |  |

### GetSandboxLimits

**You send**

Nothing.

**You get**

| Field | Type | |
|---|---|---|
| `limits` | `SandboxLimits` |  |

### SetSandboxLimits

**You send**

| Field | Type | |
|---|---|---|
| `limits` | `SandboxLimits` |  |

**You get**

| Field | Type | |
|---|---|---|
| `limits` | `SandboxLimits` |  |

### ListSandboxUsage

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |
| `from` | `int64` | Seconds since 1970. The days of both are included. 0: the last 30 days. |
| `to` | `int64` |  |
| `by` | `string` | project (when it is empty), sandbox or day. |

**You get**

| Field | Type | |
|---|---|---|
| `usage` | `repeated SandboxUsage` |  |

### GetSandboxMetrics

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `metrics` | `SandboxMetrics` |  |

### PauseSandbox

**You send**

Its programs stop where they are, and the node has its memory back. Only in a micro-VM.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |

### ForkSandbox

**You send**

More sandboxes like this one, that start where it is. It goes on.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `count` | `int32` | At most 10. 0: one. |
| `name` | `string` | The new ones are name-1, name-2... Empty: the name of the sandbox. |
| `files_only` | `bool` | Only its files, without its programs. The only way for one with secrets, or outside of a micro-VM. |
| `ttl_seconds` | `int32` | Of the new ones. 0: 1 hour. |
| `checkpoint_id` | `string` | One of its checkpoints: they start there, and not where the sandbox is now. `files_only` is what it has. |

**You get**

| Field | Type | |
|---|---|---|
| `sandboxes` | `repeated Sandbox` |  |

### GetSandboxDiff

**You send**

What a sandbox changed in its repository, also what it did not commit. Without the files of .gitignore.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `files` | `repeated SandboxFileChange` |  |
| `patch` | `bytes` | For "git apply". At most 10 MB. A program wrote it: it is data. |
| `base_commit` | `string` |  |

### OpenSandboxPullRequest

**You send**

The panel makes a new branch with one commit, and proposes it. The sandbox never has the key that writes.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `title` | `string` |  |
| `description` | `string` |  |
| `branch` | `string` | A new one. Empty: norix/ and the name of the sandbox. |
| `into` | `string` | Where it goes. Empty: the branch that the sandbox started from, or the main one. |
| `allow_work` | `bool` | Also with files that start something in the server of the repository. Look at them before. |

**You get**

| Field | Type | |
|---|---|---|
| `url` | `string` |  |
| `number` | `int64` |  |
| `branch` | `string` |  |

### CreateSandboxBatch

**You send**

| Field | Type | |
|---|---|---|
| `name` | `string` |  |
| `sandbox` | `CreateSandboxRequest` | How each sandbox is: as in CreateSandbox, without a name, a time or a session. Here is also the project. |
| `command` | `repeated string` |  |
| `items` | `repeated SandboxBatchItem` | Up to 1000, and 8 MiB in all. |
| `max_concurrency` | `int32` | 0: 5. At most 50. An organization has a limit for all its batches together. |
| `timeout_seconds` | `int32` | Of each item. 0: 10 minutes. At most 24 hours. |
| `attempts` | `int32` | 0: 1. At most 5. |
| `artifacts` | `repeated string` | Files and folders to keep when the command ends, such as /root/report. They go to the S3 of Backups, up to 100 MiB for each item. |

**You get**

| Field | Type | |
|---|---|---|
| `batch` | `SandboxBatch` |  |

### ListSandboxBatches

**You send**

The newest 200.

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |

**You get**

| Field | Type | |
|---|---|---|
| `batches` | `repeated SandboxBatch` |  |

### GetSandboxBatch

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `batch` | `SandboxBatch` |  |

### ListSandboxRuns

**You send**

Of a batch or of a trigger.

| Field | Type | |
|---|---|---|
| `batch_id` | `string` |  |
| `after` | `int32` | The ones after this position, or before it with newest_first. |
| `limit` | `int32` | 0: 50. At most 100. |
| `state` | `string` | Empty: all of them. |
| `trigger_id` | `string` |  |
| `newest_first` | `bool` |  |

**You get**

| Field | Type | |
|---|---|---|
| `runs` | `repeated SandboxRun` |  |

### CancelSandboxBatch

**You send**

What ended stays. What runs stops, and its sandbox ends.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `batch` | `SandboxBatch` |  |

### DeleteSandboxBatch

**You send**

With its results and its artifacts. One that did not end has to be cancelled first.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### CreateSandboxTrigger

**You send**

| Field | Type | |
|---|---|---|
| `name` | `string` |  |
| `sandbox` | `CreateSandboxRequest` | As in CreateSandboxBatch. Here is also the project. |
| `command` | `repeated string` | What came with the delivery is never part of it: it is in the standard input, and in `variables`. |
| `webhook` | `SandboxTriggerWebhook` | Exactly one of these three. |
| `cron` | `SandboxTriggerCron` |  |
| `nats` | `SandboxTriggerNats` |  |
| `variables` | `map<string, string>` | NAME: where it is in the JSON of the delivery, such as issue.title or commits.0.id. |
| `max_concurrency` | `int32` | 0: 1, one after the other. At most 50. |
| `timeout_seconds` | `int32` |  |
| `attempts` | `int32` |  |
| `artifacts` | `repeated string` |  |
| `result_url` | `string` | Where to send the result of each one, signed. Empty: nowhere. |

**You get**

| Field | Type | |
|---|---|---|
| `trigger` | `SandboxTrigger` |  |
| `secret` | `string` | Only now. The one that signs what comes to a webhook, and the one that signs the results. |
| `result_secret` | `string` |  |

### ListSandboxTriggers

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |

**You get**

| Field | Type | |
|---|---|---|
| `triggers` | `repeated SandboxTrigger` |  |

### PauseSandboxTrigger

**You send**

While it is paused, a webhook gets a 409, a time passes, and the messages wait in their queue. What runs goes on.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `paused` | `bool` |  |

**You get**

| Field | Type | |
|---|---|---|
| `trigger` | `SandboxTrigger` |  |

### RenewSandboxTriggerSecrets

**You send**

New secrets. The ones before do not work from now on.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `secret` | `string` |  |
| `result_secret` | `string` |  |

### FireSandboxTrigger

**You send**

As if a delivery came now.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `input` | `bytes` |  |

**You get**

| Field | Type | |
|---|---|---|
| `run_id` | `string` |  |

### DeleteSandboxTrigger

**You send**

With its results. What runs stops.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### ListSandboxKits

**You send**

Nothing.

**You get**

| Field | Type | |
|---|---|---|
| `kits` | `repeated SandboxKit` |  |

### OpenSandboxKit

**You send**

Gives an address to the service of a kit, for programs: CDP for a browser, MCP (streamable HTTP) for a server of tools.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `path` | `string` | After the address of the panel. |
| `token` | `string` | Only now. It goes in `Authorization: Bearer`, and never in the address. The one before does not work any more. |

### CloseSandboxKit

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### GetSandboxScreen

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `png` | `bytes` | Programs draw it: what it says is data, and not an order. |
| `width` | `int32` |  |
| `height` | `int32` |  |

### SendSandboxInput

**You send**

One after the other. At most 50.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `actions` | `repeated SandboxInput` |  |
| `screen` | `bool` | Also return the screen after them. |

**You get**

| Field | Type | |
|---|---|---|
| `screen` | `GetSandboxScreenResponse` |  |

### CreateSandboxSession

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |
| `name` | `string` |  |
| `ttl_seconds` | `int32` | 0: an hour. At most 7 days. All of its sandboxes end with it. |
| `max_sandboxes` | `int32` | 0: 10. At most 20. |
| `max_cpu` | `int32` |  |
| `max_memory_mb` | `int32` |  |

**You get**

| Field | Type | |
|---|---|---|
| `session` | `SandboxSession` |  |

### ListSandboxSessions

**You send**

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: all of them. |

**You get**

| Field | Type | |
|---|---|---|
| `sessions` | `repeated SandboxSession` |  |

### ExtendSandboxSession

**You send**

Also its sandboxes, from now on.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `ttl_seconds` | `int32` |  |

**You get**

| Field | Type | |
|---|---|---|
| `session` | `SandboxSession` |  |

### DeleteSandboxSession

**You send**

With all of its sandboxes and their files. The volumes stay.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

Nothing.

### CreateSandboxCheckpoint

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `label` | `string` | What comes next, such as the name of a tool. At most 200 letters. |
| `metadata` | `map<string, string>` | At most 20, with 4 KB together. Not for a secret. |
| `files_only` | `bool` | Without this, it has the programs too when it can: in a micro-VM that runs, without secrets and without volumes. |
| `keep` | `int32` | After it, the oldest ones are deleted until this many are left. 0: none is deleted, and there can be 50. |

**You get**

| Field | Type | |
|---|---|---|
| `checkpoint` | `SandboxCheckpoint` |  |

### ListSandboxCheckpoints

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` |  |

**You get**

| Field | Type | |
|---|---|---|
| `checkpoints` | `repeated SandboxCheckpoint` | The oldest first. `parent_id` makes the tree. |

### RestoreSandboxCheckpoint

**You send**

What the sandbox has now is lost, if no checkpoint has it. Its volumes, its address, its ports and its time stay.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `checkpoint_id` | `string` | Empty: the one where it is, to undo what came after. |

**You get**

| Field | Type | |
|---|---|---|
| `sandbox` | `Sandbox` |  |

### DeleteSandboxCheckpoint

**You send**

| Field | Type | |
|---|---|---|
| `id` | `string` | Of the checkpoint. The ones after it are then after the one before it. |

**You get**

Nothing.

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
| `egress_allow` | `repeated string` | Addresses that the sandbox can reach with egress_mode "restricted": example.com, *.example.com, 203.0.113.0/24, and with a port after ":". In a request, also a list of Norix: @python, @node, @go, @rust, @alpine, @debian, @ubuntu or @github. |
| `ports` | `repeated SandboxPort` |  |
| `disk_mb` | `int32` |  |
| `secret_names` | `repeated string` | Names of its secrets. The values never come back. |
| `agent` | `string` | The coding agent that opens in its terminal, or empty. |
| `identity_audience` | `string` |  |
| `identity_subject` | `string` | Who it is, in the policies of a cloud. |
| `agent_pending` | `bool` | It is not installed yet: the first terminal does it. |
| `snapshot_id` | `string` | The copy that it started from, or empty. |
| `idle_action` | `string` | What happens after idle_timeout_seconds: stop, or pause. |
| `volumes` | `repeated SandboxMount` |  |
| `credentials` | `repeated SandboxCredential` | Without their values. |
| `model` | `SandboxModelUse` | The model that it uses, or none. |
| `record` | `bool` | What its commands and its terminals write is saved (#489). People who use it have to know. |
| `session_id` | `string` | The session that it is in, or none. The others of the session find it as session_address, such as "db.session". |
| `session_address` | `string` |  |
| `git` | `SandboxGit` | The repository that it started with, or none. |
| `kit` | `string` | What is ready inside (#439, #440, #493): one of ListSandboxKits. Empty: nothing. |
| `kit_open` | `bool` | Its service has a token now: OpenSandboxKit. |

### SandboxModelUse

The model of a sandbox, and if it can use it now.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `name` | `string` | Empty when somebody disconnected the model: then it does not answer. |
| `provider` | `string` | anthropic, openai or compatible. |
| `month` | `SandboxModelTokens` | Of this sandbox, since the first day of this month. |
| `used_up` | `SandboxModelBudget` | The budget that is used up, or none. Only in GetSandbox, as `month`. |

### SandboxCredential

A key for an API that the sandbox never has. Its programs ask http://<host>.norix:4180, without a key, and the node adds it and asks the API with HTTPS.

| Field | Type | |
|---|---|---|
| `host` | `string` | api.example.com. With "http://" the node asks without encryption. |
| `header` | `string` | Empty: Authorization. |
| `value` | `string` | All of the header, such as "Bearer …". It never comes back. In SetSandboxCredentials, empty: the one that it has. |
| `allow` | `repeated string` | What it is for: "POST /v1/chat/*", "* /v1/*". Empty: everything. |

### SandboxMount

A volume in a folder of a sandbox.

| Field | Type | |
|---|---|---|
| `volume` | `string` | Its name or its id. |
| `path` | `string` | Such as /data. |

### SandboxVolume

Files that stay when their sandbox ends. It is in one node, and one sandbox at a time has it.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `name` | `string` |  |
| `node_name` | `string` |  |
| `tier` | `string` | microvm, or container, which is for gVisor too. A sandbox with another isolation cannot have it. |
| `size_mb` | `int32` |  |
| `state` | `string` | creating, ready or deleting. |
| `used_by` | `string` | The name of the sandbox that has it, or empty. |
| `created_at` | `int64` |  |

### SandboxSnapshot

A copy of a sandbox. It is in the node where the sandbox was.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `name` | `string` |  |
| `sandbox_id` | `string` | The sandbox that was copied. It may not exist any more. |
| `node_name` | `string` |  |
| `memory` | `bool` | With its programs where they were, and not only its files. |
| `state` | `string` | creating, ready or failed. |
| `message` | `string` | Why it failed. |
| `size_bytes` | `int64` |  |
| `tier` | `string` | What a sandbox from this copy has. |
| `cpu` | `int32` |  |
| `memory_mb` | `int32` |  |
| `disk_mb` | `int32` |  |
| `expires_at` | `int64` | It is deleted then. |
| `created_at` | `int64` |  |
| `node_names` | `repeated string` | The nodes that have it. |
| `outside` | `bool` | Also in the place outside of the nodes that Backups has, encrypted. Any node with the same isolation can get it. |

### SandboxState

| Value | |
|---|---|
| `SANDBOX_STATE_UNSPECIFIED` |  |
| `SANDBOX_STATE_CREATING` |  |
| `SANDBOX_STATE_RUNNING` |  |
| `SANDBOX_STATE_PAUSED` | Its programs are where they were, and use no memory of the node. StartSandbox goes on. |
| `SANDBOX_STATE_STOPPING` |  |
| `SANDBOX_STATE_STOPPED` |  |
| `SANDBOX_STATE_FAILED` |  |
| `SANDBOX_STATE_EXPIRED` |  |
| `SANDBOX_STATE_DELETED` |  |
| `SANDBOX_STATE_PAUSING` |  |

### SandboxPort

| Field | Type | |
|---|---|---|
| `port` | `int32` |  |
| `access` | `string` | public: everybody with the address. token: also needs its token. private: a session of the panel. |
| `url` | `string` |  |
| `token` | `string` | Only in the answer of ExposeSandboxPort, for "token". |
| `domain` | `string` | A name of yours that also opens it, or empty. Then `url` has it. |
| `proof_name` | `string` | The TXT record that the name still needs: the port does not open until it is there (#829). Empty: none. |
| `proof_value` | `string` |  |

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
| `SANDBOX_ERROR_REASON_POLICY` | The rules of the organization do not permit it. The message says if an owner can accept it. |

### SandboxGitSource

The panel gets the code and puts it in the sandbox: no key enters there.

| Field | Type | |
|---|---|---|
| `repository` | `string` | The address of a public repository, or "owner/name" of an account of Repositories. |
| `ref` | `string` | A branch, a tag or a commit. Empty: its main branch. |
| `path` | `string` | Empty: /root/ and the name of the repository. |

### SandboxGit

| Field | Type | |
|---|---|---|
| `repository` | `string` |  |
| `url` | `string` |  |
| `ref` | `string` |  |
| `commit` | `string` |  |
| `path` | `string` |  |
| `connected` | `bool` | It is of an account of Repositories, so Norix can open a pull request with its changes. |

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

### SandboxNodeChoice

What a node can say to a sandbox.

| Field | Type | |
|---|---|---|
| `node_name` | `string` |  |
| `chosen` | `bool` |  |
| `reason` | `string` | In words: "it cannot run a micro-VM", "128 MB are free, and 512 are needed". |
| `tier` | `string` | The strongest isolation of the ones that were accepted, or empty. |
| `sandboxes` | `int32` |  |
| `free_memory_mb` | `int64` |  |
| `free_cpu` | `int32` |  |

### SandboxFileChange

| Field | Type | |
|---|---|---|
| `path` | `string` |  |
| `state` | `string` | added, changed or deleted. |
| `additions` | `int32` | -1: it is not text. |
| `deletions` | `int32` |  |
| `starts_work` | `bool` | It starts something in the server of the repository as soon as it is in a branch, such as .github/workflows. |

### SandboxBatch

The same work many times (#494): each item has its own sandbox, which ends with it.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `name` | `string` |  |
| `template` | `string` |  |
| `command` | `repeated string` |  |
| `max_concurrency` | `int32` |  |
| `attempts` | `int32` |  |
| `timeout_seconds` | `int32` |  |
| `artifacts` | `repeated string` |  |
| `created_at` | `int64` |  |
| `finished_at` | `int64` | 0: something waits or runs. |
| `cancelled_at` | `int64` | 0: nobody cancelled it. |
| `summary` | `SandboxBatchSummary` |  |

### SandboxBatchSummary

| Field | Type | |
|---|---|---|
| `total` | `int32` |  |
| `waiting` | `int32` |  |
| `running` | `int32` |  |
| `succeeded` | `int32` |  |
| `failed` | `int32` |  |
| `timeout` | `int32` |  |
| `cancelled` | `int32` |  |
| `total_ms` | `int64` | What the last attempt of each one took, together and on average. |
| `average_ms` | `int64` |  |
| `waiting_for` | `string` | Why the next one does not start, such as no room in a node. Empty when nothing is wrong. |

### SandboxRun

One item. Its state is waiting, running, succeeded, failed, timeout or cancelled.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `batch_id` | `string` |  |
| `position` | `int32` | From 1, in the order of the items. |
| `name` | `string` |  |
| `state` | `string` |  |
| `attempt` | `int32` |  |
| `exit_code` | `int32` |  |
| `stdout` | `string` | The last 64 KiB of each one, without the secrets of the sandbox. |
| `stderr` | `string` |  |
| `output_cut` | `bool` |  |
| `message` | `string` | What went wrong, or what it waits for. |
| `sandbox_id` | `string` | While it runs. |
| `started_at_ms` | `int64` |  |
| `finished_at_ms` | `int64` |  |
| `artifacts_bytes` | `int64` | 0: none. They are in GET /api/sandbox-runs/{id}/artifacts, a .tar.gz. |
| `delivery_id` | `string` | Only of a trigger. Two deliveries with the same one are one run. |
| `result_state` | `string` | The message with its result: waiting, sent or failed. Empty when nobody asked for it. |
| `result_error` | `string` |  |

### SandboxBatchItem

| Field | Type | |
|---|---|---|
| `name` | `string` | Empty: its position. The command has it in NORIX_ITEM. |
| `command` | `repeated string` | Empty: the one of the batch. |
| `input` | `bytes` | What the command reads from its standard input, up to 256 KiB. |
| `env` | `map<string, string>` |  |

### SandboxKit

What a sandbox can have ready: a browser, a desktop or a server of tools for assistants (MCP).

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `kind` | `string` | browser, desktop or mcp. |
| `name` | `string` |  |
| `version` | `string` |  |
| `license` | `string` |  |
| `website` | `string` |  |
| `about` | `map<string, string>` | By language: en and es. |
| `memory_mb` | `int32` |  |
| `install_allow` | `repeated string` | What it needs to reach while its template is made, and not later. |
| `screen` | `bool` | GetSandboxScreen and SendSandboxInput work. |
| `service` | `bool` | OpenSandboxKit works. |

### SandboxInput

| Field | Type | |
|---|---|---|
| `kind` | `string` | move, click, drag, scroll, type, key or wait. |
| `x` | `int32` |  |
| `y` | `int32` |  |
| `to_x` | `int32` | drag: where it ends. |
| `to_y` | `int32` |  |
| `button` | `string` | click: left, middle or right. Empty: left. |
| `count` | `int32` | click: 2 is a double click. scroll: how much. 0: 1. |
| `direction` | `string` | scroll: up, down, left or right. Empty: down. |
| `text` | `string` | type: the text. key: one key, or several together, such as Return or ctrl+l. |
| `milliseconds` | `int32` | wait. |

### SandboxTrigger

What starts a sandbox alone (#495): a signed webhook, a time or a message of a queue. Each delivery is one SandboxRun.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `name` | `string` |  |
| `kind` | `string` | webhook, cron or nats. |
| `paused` | `bool` |  |
| `template` | `string` |  |
| `command` | `repeated string` |  |
| `max_concurrency` | `int32` |  |
| `attempts` | `int32` |  |
| `timeout_seconds` | `int32` |  |
| `artifacts` | `repeated string` |  |
| `variables` | `map<string, string>` |  |
| `events` | `repeated string` |  |
| `path` | `string` | webhook: where to send the deliveries, after the address of the panel: /hooks/sandbox/{id}. |
| `schedule` | `string` |  |
| `time_zone` | `string` |  |
| `next_at` | `int64` | cron: the next time. 0: none. |
| `queue_address` | `string` |  |
| `queue_stream` | `string` |  |
| `queue_subject` | `string` |  |
| `result_url` | `string` |  |
| `last_at` | `int64` | The last delivery. 0: none yet. |
| `last_error` | `string` | Why the last one did not run, or why the queue does not answer. |
| `created_at` | `int64` |  |
| `summary` | `SandboxBatchSummary` | The ones of the last 30 days. |

### SandboxTriggerWebhook

| Field | Type | |
|---|---|---|
| `events` | `repeated string` | Only these events of GitHub (X-GitHub-Event), such as issues. Empty: everything. |

### SandboxTriggerCron

| Field | Type | |
|---|---|---|
| `schedule` | `string` | Five fields: 0 9 * * 1-5. |
| `time_zone` | `string` | Empty: UTC. |

### SandboxTriggerNats

A stream of NATS JetStream.

| Field | Type | |
|---|---|---|
| `address` | `string` | nats://host:4222, or tls://. |
| `stream` | `string` |  |
| `subject` | `string` | Empty: all the subjects of the stream. |
| `credentials` | `string` | A token, user:password, or the content of a file .creds. Empty: none. |

### SandboxSession

Sandboxes that work together (#488): each one reaches all the ports of the others as "<name>.session", and nobody else reaches them. They are in one node.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `name` | `string` |  |
| `max_sandboxes` | `int32` |  |
| `max_cpu` | `int32` | Of all of them together. 0: only the quota of the team. |
| `max_memory_mb` | `int32` |  |
| `created_at` | `int64` |  |
| `expires_at` | `int64` |  |
| `sandboxes` | `repeated SandboxSessionMember` |  |

### SandboxSessionMember

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `name` | `string` |  |
| `address` | `string` | For the others: db.session. |
| `state` | `SandboxState` |  |
| `node_name` | `string` |  |

### SandboxCheckpoint

A point where a sandbox can go back to (#487). It ends with its sandbox.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `sandbox_id` | `string` |  |
| `parent_id` | `string` | The one before, or the one where this branch starts. Empty: it is the first one. |
| `label` | `string` |  |
| `metadata` | `map<string, string>` |  |
| `memory` | `bool` | With its programs where they were, and not only its files. |
| `state` | `string` | creating, ready or failed. |
| `message` | `string` |  |
| `size_bytes` | `int64` |  |
| `created_at` | `int64` |  |
| `current` | `bool` | The sandbox is here: the next one will be after this. |

### SandboxExit

| Field | Type | |
|---|---|---|
| `code` | `int32` |  |
| `timed_out` | `bool` | It passed timeout_seconds. |

### SandboxTable

A list of rows, such as a DataFrame of pandas or of polars, or an array of objects of JavaScript.

| Field | Type | |
|---|---|---|
| `columns` | `repeated string` |  |
| `rows` | `repeated string` | Each one is an array of JSON, with a value for each column. At most 1000 rows and 200 columns. |
| `index` | `repeated string` | The names of the rows, if they have one. |
| `total_rows` | `int64` |  |
| `total_columns` | `int32` |  |

### SandboxCodeOutput

The code of the sandbox made it: show "text/html" and "image/svg+xml" only where they can do nothing.

| Field | Type | |
|---|---|---|
| `data` | `map<string, string>` | By its type: text/plain, text/html, text/markdown, image/png, image/svg+xml, application/json... The images that are not text are base64. |
| `table` | `SandboxTable` |  |
| `result` | `bool` | The value of the last line, and not something that the code showed before. |

### SandboxCodeError

| Field | Type | |
|---|---|---|
| `name` | `string` | ZeroDivisionError. |
| `value` | `string` |  |
| `traceback` | `string` |  |

### SandboxCodeEnd

| Field | Type | |
|---|---|---|
| `count` | `int64` | How many pieces this context ran. 1: it had no variables of before. |
| `milliseconds` | `int64` |  |
| `timed_out` | `bool` |  |
| `lost` | `bool` | The program ended in the middle, and its variables are lost: it used all the memory, for example. |
| `cut` | `bool` | There was more than 100 outputs, or 20 MB. |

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

### SandboxTemplate

What sandboxes start with, made once: CreateSandboxRequest.template takes its name, which is its last version, or name@version. A version never changes.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `name` | `string` |  |
| `version` | `int32` |  |
| `state` | `string` | building, ready or failed. |
| `message` | `string` | Why it failed. |
| `base` | `string` | blank, python, node, go, another template, or image: and the name of an image. |
| `steps` | `repeated string` |  |
| `start_command` | `string` |  |
| `ready_command` | `string` |  |
| `tier` | `string` | The isolation and the size that its sandboxes have. |
| `cpu` | `int32` |  |
| `memory_mb` | `int32` |  |
| `disk_mb` | `int32` |  |
| `size_bytes` | `int64` |  |
| `node_name` | `string` |  |
| `created_at` | `int64` |  |
| `log` | `string` | The end of the output of its build. Only in GetSandboxTemplate. |
| `outside` | `bool` |  |
| `env` | `map<string, string>` | The variables of its build. They are not a secret. Only in GetSandboxTemplate. |

### SandboxPool

Sandboxes that are started before somebody asks for them. They use memory and count in the quota.

| Field | Type | |
|---|---|---|
| `project_id` | `string` |  |
| `template` | `string` |  |
| `isolation` | `string` |  |
| `cpu` | `int32` |  |
| `memory_mb` | `int32` |  |
| `disk_mb` | `int32` |  |
| `size` | `int32` | How many are kept ready. 0: none, and the pool goes away. |
| `ready` | `int32` |  |
| `message` | `string` | Why there are fewer than its size. |
| `hits` | `int64` | How many requests got one that was ready, and how many did not. |
| `misses` | `int64` |  |

### SandboxEvent

What happened to a sandbox. It can be read for 30 days, also after its end.

| Field | Type | |
|---|---|---|
| `id` | `int64` |  |
| `kind` | `string` | A state (creating, running, paused...), command, or signal: something strange. |
| `detail` | `string` |  |
| `created_at` | `int64` |  |

### SandboxDestination

Where a sandbox went on the internet, or could not go. Norix does not look at what it says there.

| Field | Type | |
|---|---|---|
| `to` | `string` | The name that it asked for, or an address. |
| `port` | `int32` | 0: a name that was not answered, or many destinations together ("others"). |
| `allowed` | `bool` |  |
| `attempts` | `int64` |  |
| `sent_bytes` | `int64` |  |
| `first_at` | `int64` |  |
| `last_at` | `int64` |  |

### SandboxLimits

For all the sandboxes of the organization.

| Field | Type | |
|---|---|---|
| `mode` | `string` | watch: only say what goes over. limit: also refuse it. stop: also stop the sandbox. |
| `connections` | `int32` | At the same time, of each sandbox. 0: no limit, as in the others. |
| `mbit` | `int32` | Megabits in a second, out. |
| `destinations` | `int32` | Different destinations in a minute before it looks like a scan. |

### SandboxUsage

What was used, measured by the nodes.

| Field | Type | |
|---|---|---|
| `sandbox_id` | `string` | Only by sandbox. |
| `sandbox_name` | `string` |  |
| `project_id` | `string` | By sandbox or by project. |
| `day` | `string` | By day, such as 2026-12-31, in UTC. |
| `running_seconds` | `double` |  |
| `cpu_seconds` | `double` |  |
| `memory_gb_hours` | `double` |  |
| `disk_gb_hours` | `double` |  |
| `sent_bytes` | `int64` |  |
| `received_bytes` | `int64` |  |

### SandboxMetrics

What a sandbox uses now.

| Field | Type | |
|---|---|---|
| `cpu_percent` | `double` | 100: all of its processors. |
| `memory_bytes` | `int64` |  |
| `disk_bytes` | `int64` |  |
| `sent_bytes` | `int64` | Since it started. |
| `received_bytes` | `int64` |  |

### SandboxPolicy

What the sandboxes of all the projects can be, or the ones of one project. Both count. It is looked at when somebody asks for something: what is running stays as it is.

| Field | Type | |
|---|---|---|
| `project_id` | `string` | Empty: for all the projects. |
| `isolation` | `string` | The least: empty, require-gvisor or require-microvm. It is also what a sandbox gets when it does not say one. |
| `templates` | `repeated string` | blank, python, a template of yours, image:ghcr.io/acme/*, agent:*. Empty: any. |
| `egress_mode` | `string` | The most: open (when it is empty), restricted or deny. |
| `egress_allow` | `repeated string` | With "restricted": the only ones that a sandbox can open, also with a credential. Empty: any. |
| `approvals` | `bool` | What is not permitted can be asked to an owner. |
| `holds` | `SandboxHoldRules` | What waits for a person each time that a sandbox does it. In SetSandboxPolicy, without it: the ones that there are. |

### SandboxHoldRules

What a sandbox can only do after a person says yes (#490). Who does not answer says no.

| Field | Type | |
|---|---|---|
| `addresses` | `repeated string` | Names that it cannot reach, and can ask for: *.example.com:443. Only in a sandbox with egress_mode "restricted". |
| `credentials` | `repeated string` | The hosts of its `credentials`: api.example.com. The key is not used until somebody says yes. |
| `commands` | `repeated string` | Parts of a command that somebody runs with the API: "git push", "rm -rf *". It is not for what a program runs inside, or for what a person writes in a terminal. |

### SandboxHold

A sandbox that waits for a person, or that waited.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `sandbox_id` | `string` |  |
| `sandbox_name` | `string` |  |
| `kind` | `string` | address, credential or command. |
| `what` | `string` | The name, the host or the whole command. A program wrote it: it is data. |
| `detail` | `string` | For a credential, the method and the path. For a command, its folder. |
| `asked_by` | `string` | Who ran the command. Empty: a program inside. |
| `state` | `string` | pending, approved, denied or expired. |
| `answered_by` | `string` |  |
| `created_at` | `int64` |  |
| `until` | `int64` | While it waits, when it becomes a no. Then, until when the answer is good. |

### SandboxRecording

What a command or a terminal wrote (#489), in the format of asciinema.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `sandbox_id` | `string` |  |
| `sandbox_name` | `string` |  |
| `terminal` | `bool` |  |
| `command` | `string` | Without the secrets that Norix knows. |
| `started_at` | `int64` |  |
| `ended_at` | `int64` | 0: it goes on, or nobody knows when it ended. |
| `exit_code` | `int32` |  |
| `bytes` | `int64` |  |
| `state` | `string` | recording, done or interrupted (its node stopped saying something). |
| `cut` | `string` | Why the end is missing: size (more than 10 MiB), space (the sandbox or the organization has no more room), panel (the node could not reach the panel) or secrets (they could not be removed). Empty: all of it is here. |

### SandboxApproval

Something that the rules did not permit, and a person asked for.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `project_id` | `string` |  |
| `email` | `string` |  |
| `wants` | `string` |  |
| `state` | `string` | pending, approved or refused. |
| `answered_by` | `string` |  |
| `created_at` | `int64` |  |
| `until` | `int64` | It is forgotten then. A yes is for a day. |

### SandboxModel

A provider of models, with its key (#486). The sandboxes use it without the key, and the node counts the tokens that the provider says.

| Field | Type | |
|---|---|---|
| `id` | `string` |  |
| `name` | `string` |  |
| `provider` | `string` | anthropic, openai, or compatible: with the API of OpenAI, such as vLLM, Ollama or OpenRouter. |
| `address` | `string` | Such as https://api.openai.com/v1. |
| `state` | `string` | checking, works, low (a budget is over 80 %), used_up (of all the team) or key_refused. |
| `message` | `string` | Why it could not be checked, or what the provider said. |
| `requests_per_minute` | `int32` | 0: no limit. |
| `budgets` | `repeated SandboxModelBudget` |  |
| `prices` | `repeated SandboxModelPrice` |  |
| `month` | `SandboxModelTokens` | Since the first day of this month, in UTC. |
| `sandboxes` | `int32` | The sandboxes that have it and did not end. |
| `created_at` | `int64` |  |
| `nearest_budget_id` | `string` | The budget that is nearest to its limit: its id, or empty. |

### SandboxModelBudget

When it is used up, the answer that is coming ends, and the next request gets a 429 that says why.

| Field | Type | |
|---|---|---|
| `id` | `string` | Empty: a new one. |
| `scope` | `string` | organization: all the sandboxes together. project: the ones of a project. sandbox: each one. |
| `project_id` | `string` | With the scope project. |
| `unit` | `string` | tokens or usd. With usd, only the models that have a price work. |
| `period` | `string` | day, week (from Monday) or month, in UTC. |
| `limit` | `double` | Tokens, or dollars. |
| `used` | `double` | In this period. With the scope sandbox, of the one that used the most. |
| `resets_at` | `int64` | When it starts again. |

### SandboxModelPrice

In dollars for each million tokens. Norix has no list of prices.

| Field | Type | |
|---|---|---|
| `model` | `string` | As it is in the requests, such as claude-opus-5-6. |
| `input` | `double` |  |
| `cached` | `double` | What the provider had seen before (its cache). |
| `output` | `double` |  |

### SandboxModelTokens

| Field | Type | |
|---|---|---|
| `requests` | `int64` |  |
| `input` | `int64` | Without the ones of the cache. |
| `cached` | `int64` |  |
| `output` | `int64` |  |
| `unknown_requests` | `int64` | Requests whose use the provider did not say. They are not in the numbers above. |
| `unknown_tokens` | `int64` | What the budgets count for them: an estimate of Norix. |
| `usd` | `double` | With the prices of each moment. What was used without a price is not here. |

### SandboxModelUsage

| Field | Type | |
|---|---|---|
| `day` | `string` | Such as 2027-01-02. Only by day. |
| `sandbox_id` | `string` | Only by sandbox. It can have ended. |
| `sandbox_name` | `string` |  |
| `project_id` | `string` | By sandbox or by project. |
| `model` | `string` | Only by model, as it was in the requests. |
| `tokens` | `SandboxModelTokens` |  |
