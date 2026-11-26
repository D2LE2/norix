# Sandboxes

Ephemeral isolated environments for one-off commands (`#50`). Quotas and TTLs apply; the control plane destroys expired sandboxes in the background.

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
| `--egress` | `run`, `create` | `restricted` | Network egress mode for the sandbox. |

The CLI always asks for a micro-VM: `run` sends `preferMicrovm: true` and the server always prefers a micro-VM for `exec`. There is no `--no-prefer-microvm` flag, and `--template container` does not opt out when you use the CLI, because the explicit preference takes precedence on the server. The micro-VM is only used when the control plane has the micro-VM assets configured (see below); otherwise the command runs in a container. To force a container from your own client, call `RunSandbox` with `template: "container"` and without `preferMicrovm`, or leave `NORIX_MICROVM_KERNEL` / `NORIX_MICROVM_ROOTFS` unset on the control plane.

JSON output: `norix --output json sandbox run …`.

## API

Connect JSON (same auth as the rest of the control plane):

- `v1.SandboxService/ListSandboxes`
- `v1.SandboxService/CreateSandbox`
- `v1.SandboxService/ExecSandbox` (`timeoutSeconds` optional)
- `v1.SandboxService/DestroySandbox`
- `v1.SandboxService/RunSandbox` — one-shot create → exec → destroy

Team soft quotas (`max_sandboxes`, CPU, memory) return `FailedPrecondition` when exceeded. Hard env caps (`NORIX_MAX_*`) still apply.

## Isolation: container vs micro-VM

| Runtime | When |
|---|---|
| **container** (docker/nerdctl) | Default. Warm-pool `norix-sandbox-*` containers when available; otherwise `docker run --rm` with `--network none` unless egress is `allow`/`open` |
| **microvm** | Prefer when `/dev/kvm` exists **and** `NORIX_MICROVM_KERNEL` + `NORIX_MICROVM_ROOTFS` point at readable assets **and** `cloud-hypervisor` is on `PATH`. Falls back to container if launch fails. Micro-VM isolation is **Experimental**; the remaining work is tracked in `#340` and `#342` |

Control-plane exec timeout override: `NORIX_SANDBOX_EXEC_TIMEOUT` (seconds or Go duration, e.g. `90s`).

## UI

**Sandboxes** in the dashboard lists project sandboxes, creates with TTL/template, and destroys. Use the CLI for `run` / `exec` streaming to a terminal.
