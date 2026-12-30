# Micro-VM isolation model (#46)

> **Experimental.** The guest starts, but it does not run the command of your image yet ([#342](https://github.com/D2LE2/norix/issues/342)), so it is not useful for a real app. It is planned for [v1.3.0](https://github.com/D2LE2/norix/milestone/6).

Norix can place apps in a **Cloud Hypervisor** guest when the agent has KVM and boot assets. Containers remain the default runtime; micro-VM is opt-in via app `runtime=microvm` / isolation mode.

## Threat model (short)

| Boundary | Container | Micro-VM |
|---|---|---|
| Shared host kernel | Yes | **No** — guest has its own kernel |
| Escape via kernel bug | High blast radius | Limited to guest + VMM |
| Needs hardware | cgroup/namespace | **KVM** (`/dev/kvm`) |
| Cold start | Seconds (pull) | Hundreds of ms–seconds (boot + rootfs) |

That is the goal for code that you do not trust. Today, use containers, and only for code that you trust.

## Boot assets

| Asset | How to get it |
|---|---|
| Kernel | `scripts/microvm/fetch-kernel.sh` (pinned Firecracker CI `vmlinux`) or set `NORIX_MICROVM_KERNEL` |
| Rootfs | `scripts/microvm/oci-to-rootfs.sh <image> out.ext4` or let the agent convert the app image |
| Hypervisor | `cloud-hypervisor` on `PATH` (override `NORIX_CLOUD_HYPERVISOR`) |

`images/kernel/**/vmlinux` is gitignored (large binary). CI and operators fetch via the script.

## OCI → rootfs

```bash
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 /var/lib/norix/rootfs.ext4 512
```

Requires docker/nerdctl + e2fsprogs + loop-mount (root/sudo). The script injects `/sbin/init` when the image has no PID 1 so the guest stays up for reconcile/logs.

At runtime, if `NORIX_MICROVM_ROOTFS` is unset, the agent runs the same conversion for the app’s OCI image into `workdir/microvm/<id>/rootfs.ext4`.

## Life of a guest (#371)

- **Running** means that the hypervisor of that guest is alive. If it ends, the app shows that it does not answer, and the agent starts it again in the next cycle, with the same disk.
- A new image or a new deployment restarts the guest: the agent stops it, prepares the new disk next to the old one, and changes them when it is complete. The disk of a live guest is never written. What the guest wrote in the old disk is lost, as in a container.
- If the image cannot be prepared, the deployment fails and the guest stays stopped.
- The agent only stops the hypervisor of that guest. If its PID belongs to another program now, for example after a restart of the server, that program gets no signal.

## Networking & logs

- **TAP**: agent creates `nx…` tap and passes it to Cloud Hypervisor when `ip tuntap` succeeds (`CAP_NET_ADMIN`).
- **host_port**: best-effort `iptables` DNAT to `NORIX_MICROVM_GUEST_IP`:`NORIX_MICROVM_GUEST_PORT` (defaults `192.168.249.2:80`). You must bridge the tap into that subnet (or change the env).
- **Logs**: `hv.log` under the app micro-VM dir is tailed into observed `log_lines` / UI logs.

Without TAP privileges the guest still boots; the agent records that `host_port` was not published.

## Scheduler

`isolation_mode=microvm_required` / `require_kvm` rejects nodes without KVM (see Sprint 11). Soft preference can fall back to containers at the platform layer. Sandboxes always run in a container.

## Smoke / CI

```bash
./test/microvm/smoke.sh
```

Always builds rootfs + fetches kernel. Boots Cloud Hypervisor only when `/dev/kvm` and the binary exist. Skip with `SKIP_MICROVM_E2E=1`.

## Firecracker (#51)

Set `NORIX_MICROVM_HYPERVISOR=firecracker` (or `auto` to prefer Firecracker when on `PATH`).

```bash
./scripts/microvm/fetch-firecracker-kernel.sh
export NORIX_MICROVM_KERNEL=$PWD/images/kernel/firecracker/vmlinux
export NORIX_MICROVM_HYPERVISOR=firecracker
# optional: NORIX_FIRECRACKER_JAILER=1 when jailer is installed
./test/microvm/smoke-firecracker.sh
```

Firecracker uses an ELF `vmlinux` (not the Alpine bzImage used for Cloud Hypervisor). The agent writes `firecracker.json` and launches with `--config-file`, sharing the same OCI→rootfs, TAP, and log-tail lifecycle as CH.

## Related

- Firecracker GA path: `#51`
- Sandboxes one-shot: `#50` / `docs/user/sandboxes.md`
- Agent README micro-VM env table
