# Sandboxes

> **Experimental.** A sandbox is a container on the server of the panel. Do not use it for code that you do not trust: [why](#isolation-container-vs-micro-vm).

Temporary containers for one-off commands (`#50`). Quotas and TTLs apply; the panel destroys expired sandboxes in the background.

## CLI (`norix sandbox`)

Authenticate with a PAT (`norix login --token …` or `NORIX_TOKEN`).

```bash
# One-shot: create → run → destroy (prints output; exit code matches the command)
norix sandbox run --project <project-id> -- echo hello

# Long-lived sandbox
norix sandbox create --project <project-id> --name lab --ttl 1800 --template python
norix sandbox exec --id <sandbox-id> -- python -c 'print(1+1)'
norix sandbox list --project <project-id>
norix sandbox destroy --id <sandbox-id>
```

Useful flags:

| Flag | Applies to | Default | Meaning |
|---|---|---|---|
| `--timeout` | `run`, `exec` | `60` | Soft exec cap in seconds (maximum 600). |
| `--template` | `run`, `create` | `blank` | Image hint: `python`, `node`, `go`, `container` or `blank`. |
| `--ttl` | `run`, `create` | `600` (`run`) / `3600` (`create`) | TTL backstop in case cleanup fails. |
| `--egress` | `run`, `create` | `restricted` | Internet access for the sandbox. |

Commands always run in a container. The `--prefer-microvm` flag is still accepted, but it has no effect, and the output says so.

JSON output: `norix --output json sandbox run …`.

## API

Connect JSON (same auth as the rest of the panel):

- `v1.SandboxService/ListSandboxes`
- `v1.SandboxService/CreateSandbox`
- `v1.SandboxService/ExecSandbox` (`timeoutSeconds` optional)
- `v1.SandboxService/DestroySandbox`
- `v1.SandboxService/RunSandbox` — one-shot create → exec → destroy

Team soft quotas (`max_sandboxes`, CPU, memory) return `FailedPrecondition` when exceeded. Hard env caps (`NORIX_MAX_*`) still apply.

## Isolation: container vs micro-VM

| Runtime | When |
|---|---|
| **container** (docker/nerdctl) | Always. One container per sandbox, without network unless its internet access is `open` |
| **microvm** | Not available for sandboxes yet. A micro-VM starts, but it cannot receive your command ([#342](https://github.com/D2LE2/norix/issues/342)) |

A container shares the kernel of the server. Do not use sandboxes for code that you do not trust.

### Where they run, and what can go wrong

A sandbox runs in the Docker of the **server of the panel**, never on another node. That server has the database and the keys of Norix, so it is the one at risk:

| If | Then |
|---|---|
| A program leaves its container | It is on the server of the panel, with everything that Norix knows |
| The panel has the Docker socket, which sandboxes need | Whoever takes control of the panel controls that server too. That is why the installer does not give it: see [Docker socket](./docker-socket.md) |
| A sandbox uses all of its CPU and memory | Its limits stop it, but it shares the server with the panel |

What reduces the risk, in every sandbox. CI checks each one from inside the container:

- Nothing of the server inside: no folders, no devices and no Docker socket.
- No root powers beyond the usual ones for files and users, and no way to get more.
- The filter of Docker for dangerous calls to the kernel (seccomp), also if you turned it off for other containers.
- No network unless you ask for it.
- Limits of memory, processors, processes and disk, and an end for each one. The panel looks at the disk every 30 seconds and removes the sandbox that wrote too much, so it can go over the limit for a moment.
- With `NORIX_SANDBOX_READ_ONLY=1`, the sandbox can only write in `/tmp` and `/root`, in memory. Then it cannot install packages of the system.

Give the role of administrator, which creates them, only to people you trust.

If you use them on a server that matters: keep the panel on a machine of its own without apps, do not enable them when several clients share the panel, and check what is left with `docker ps -a --filter label=norix.sandbox=1`.

**KVM** (`/dev/kvm`) is not used by sandboxes yet. It is only for [apps in a micro-VM](./microvm-isolation.md), on the node where they run.

## Limits

| Setting | Default | Maximum |
|---|---|---|
| CPU | 1 | 64 |
| Memory | 512 MB | 262144 MB |
| TTL | 1 hour | 7 days |
| Output of a command | | 1 MiB; the rest is dropped |
| Processes | | 512 |
| Disk | 5 GB for everything that it writes, and for one file | `NORIX_SANDBOX_DISK_MB` |

- Sandboxes run on the server of the panel and need Docker there. If the panel has no access to Docker, creating a sandbox fails. See [Docker socket](./docker-socket.md).
- The container is removed when the sandbox is destroyed, and ends on its own when the TTL is over.
- A command that takes too long is stopped and returns exit code 124. Programs that it left in the background can live until the sandbox ends.
- `NORIX_SANDBOX_WARM_POOL_SIZE` keeps some sandboxes started for each organization, so new ones with the default settings are ready sooner. They use memory all the time. The default is 0.

Panel exec timeout override: `NORIX_SANDBOX_EXEC_TIMEOUT` (seconds or Go duration, e.g. `90s`).

## Panel

**Sandboxes** shows the ones that still exist and how much time each one has left. To create one, write a name and choose what it starts with (empty, Python, Node.js or Go) and when it is deleted. It has no internet, 1 processor and 512 MB; for other values, use the CLI. Its page gives the command to run something in it.

If the panel has no access to Docker, the page says so before you create one. That is how the Docker installation starts: see [Docker socket](./docker-socket.md).
