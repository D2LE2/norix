# Micro-VM isolation model (#46)

> **Experimental.** This page is about apps. The guest runs the program of the image, with the variables of the image (#342). It does not get the variables of the app yet, and you connect its network by hand, so use it only to try. To run code that you do not trust, use a [sandbox](./sandboxes.md#micro-vms), which has all of that in a micro-VM.

Norix can place apps in a **Cloud Hypervisor** guest when the agent has KVM and boot assets. Containers remain the default runtime; micro-VM is opt-in via app `runtime=microvm` / isolation mode.

## Threat model (short)

| Boundary | Container | Micro-VM |
|---|---|---|
| Shared host kernel | Yes | **No** — guest has its own kernel |
| Escape via kernel bug | High blast radius | Limited to guest + VMM |
| Needs hardware | cgroup/namespace | **KVM** (`/dev/kvm`) |
| Cold start | Seconds (pull) | Hundreds of ms–seconds (boot + rootfs) |

That is the goal for code that you do not trust. Today, use containers, and only for code that you trust.

## What a node needs

- `/dev/kvm`. A rented server may not have it: `ls /dev/kvm` says so.
- Cloud Hypervisor **v54 or newer**, and a kernel for the guests. This downloads the ones that Norix is tested with (Cloud Hypervisor v55.0, Linux 7.2.8), checks them and puts them in `/opt/norix/microvm`, where the agent looks:

```bash
sudo ./scripts/microvm/fetch.sh
```

`NORIX_CLOUD_HYPERVISOR` and `NORIX_MICROVM_KERNEL` choose others. [What was measured with each version](../adr/ADR-011-sandbox-control-plane-guest-snapshots.md#update-of-2026-12-31-the-version-of-cloud-hypervisor).

## OCI → rootfs

```bash
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 /var/lib/norix/rootfs.ext4 512
```

Requires docker/nerdctl + e2fsprogs + loop-mount (root/sudo). The script adds `/sbin/norix-init`, which starts the `ENTRYPOINT` and `CMD` of the image, in its folder and with its variables. The guest ends when its program ends, and the agent starts it again.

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

`isolation_mode=microvm_required` / `require_kvm` rejects nodes without KVM (see Sprint 11). Soft preference can fall back to containers at the platform layer.

## Smoke / CI

```bash
./test/microvm/smoke.sh                       # without KVM it only builds the disk, and says so
NORIX_REQUIRE_KVM=1 ./test/microvm/smoke.sh   # without KVM it fails
```

CI uses the second one: a green job started a guest. [How it gets KVM](../runbooks/CI_KVM_RUNNER.md).

## Firecracker (#51)

Frozen: it still starts, and gets nothing new. `NORIX_MICROVM_HYPERVISOR=firecracker` chooses it. With `auto`, the agent uses Cloud Hypervisor, and Firecracker only when it is the only one installed.

```bash
sudo ./scripts/microvm/fetch.sh
export NORIX_MICROVM_HYPERVISOR=firecracker
# optional: NORIX_FIRECRACKER_JAILER=1 when jailer is installed
./test/microvm/smoke-firecracker.sh
```

It uses the same kernel as Cloud Hypervisor, tried with Firecracker v1.19.0. The agent writes `firecracker.json` and launches with `--config-file`, sharing the same OCI→rootfs, TAP, and log-tail lifecycle as CH.

## Related

- Firecracker GA path: `#51`
- Sandboxes one-shot: `#50` / `docs/user/sandboxes.md`
- Agent README micro-VM env table
