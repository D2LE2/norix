# Micro-VM boot assets (#46)

Large binaries are **not** committed.

## Hypervisor and kernel

```bash
sudo ./scripts/microvm/fetch.sh        # both in /opt/norix/microvm, where the agent looks
```

The versions and their checksums are in the script. [ADR-011](../docs/adr/ADR-011-sandbox-control-plane-guest-snapshots.md) says why those.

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
