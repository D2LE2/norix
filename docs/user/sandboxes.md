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

Useful flags on `run` / `exec`:

| Flag | Default | Meaning |
|---|---|---|
| `--timeout` | `60` | Soft exec cap (seconds, max 600) |
| `--template` | `blank` | Image hint (`python` / `node` / `go` / `blank`). Use `container` to skip micro-VM preference |
| `--ttl` | `600` (`run`) / `3600` (`create`) | TTL backstop if cleanup fails |
| `--prefer-microvm` / `--no-prefer-microvm` | prefer | Try micro-VM when the control plane has KVM + assets |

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
| **microvm** | Prefer when `/dev/kvm` exists **and** `NORIX_MICROVM_KERNEL` + `NORIX_MICROVM_ROOTFS` point at readable assets **and** `cloud-hypervisor` is on `PATH`. Falls back to container if launch fails. Full Firecracker GA is tracked in `#51` / `#46` |

Control-plane exec timeout override: `NORIX_SANDBOX_EXEC_TIMEOUT` (seconds or Go duration, e.g. `90s`).

## UI

**Sandboxes** in the dashboard lists project sandboxes, creates with TTL/template, and destroys. Use the CLI for `run` / `exec` streaming to a terminal.
