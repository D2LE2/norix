# Micro-VM boot assets (#46)

Large binaries are **not** committed (`images/kernel/**/vmlinux` is gitignored).

## Kernel

```bash
./scripts/microvm/fetch-kernel.sh images/kernel/v54/vmlinux
export NORIX_MICROVM_KERNEL="$PWD/images/kernel/v54/vmlinux"
```

Override URL with `NORIX_MICROVM_KERNEL_URL` if you pin a different build.

## Rootfs

```bash
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 /var/lib/norix/demo.ext4 512
export NORIX_MICROVM_ROOTFS=/var/lib/norix/demo.ext4
```

Or leave `NORIX_MICROVM_ROOTFS` unset and let the agent convert each workload OCI image on first reconcile.

## Docs

- EN: [`docs/user/microvm-isolation.md`](../docs/user/microvm-isolation.md)
- ES: [`docs/user/es/microvm-isolation.md`](../docs/user/es/microvm-isolation.md)
- Smoke: `./test/microvm/smoke.sh`
