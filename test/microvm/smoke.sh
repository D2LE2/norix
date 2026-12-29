#!/usr/bin/env bash
# Micro-VM smoke (#46). Builds a demo rootfs always; boots only when KVM + CH exist.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

SKIP="${SKIP_MICROVM_E2E:-0}"
if [[ "$SKIP" == "1" ]]; then
  echo "SKIP_MICROVM_E2E=1 — skipping"
  exit 0
fi

chmod +x scripts/microvm/oci-to-rootfs.sh scripts/microvm/fetch-kernel.sh

OUT_DIR="${NORIX_MICROVM_SMOKE_DIR:-/tmp/norix-microvm-smoke}"
mkdir -p "$OUT_DIR"
ROOTFS="$OUT_DIR/demo.ext4"
KERNEL="$OUT_DIR/vmlinuz"
INITRD="$OUT_DIR/initramfs.cpio.gz"

echo "==> OCI → rootfs (alpine:3.20)"
docker pull -q alpine:3.20
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 "$ROOTFS" 256
[[ -s "$ROOTFS" ]]

echo "==> fetch kernel (+ initramfs when needed)"
# Force refresh of alpine assets in smoke (don't reuse a bad Firecracker vmlinux).
rm -f "$KERNEL" "$INITRD"
# Prefer in-tree CH kernel when present (virtio built-in, no initrd).
if [[ -s images/kernel/v54/vmlinux ]]; then
  cp -f images/kernel/v54/vmlinux "$KERNEL"
  echo "using images/kernel/v54/vmlinux"
else
  ./scripts/microvm/fetch-kernel.sh "$KERNEL" "$INITRD"
fi
[[ -s "$KERNEL" ]]

if [[ ! -e /dev/kvm ]]; then
  echo "No /dev/kvm — rootfs+kernel build OK; boot skipped (set runner with KVM for full E2E)"
  exit 0
fi

CH_BIN="${NORIX_CLOUD_HYPERVISOR:-cloud-hypervisor}"
if ! command -v "$CH_BIN" >/dev/null 2>&1; then
  echo "cloud-hypervisor not on PATH — rootfs+kernel OK; boot skipped"
  exit 0
fi

echo "==> boot cloud-hypervisor (10s timeout)"
LOG="$OUT_DIR/ch.log"
BOOT_ARGS=(
  --kernel "$KERNEL"
  --disk "path=$ROOTFS,readonly=false,image_type=raw"
  --cpus boot=1
  --memory size=256M
  --cmdline "console=ttyS0 root=/dev/vda rw init=/sbin/norix-init"
  --serial tty
  --console off
)
if [[ -s "$INITRD" ]]; then
  BOOT_ARGS+=(--initramfs "$INITRD")
fi
set +e
timeout 10s "$CH_BIN" "${BOOT_ARGS[@]}" >"$LOG" 2>&1
rc=$?
set -e
echo "--- ch.log (tail) ---"
tail -n 60 "$LOG" || true
# Config/parse errors must fail the smoke (CH present means we expect a real boot attempt).
if rg -q 'ParsingConfig|ImageTypeRequired|Kernel lacks PVH|Fatal error' "$LOG"; then
  echo "cloud-hypervisor rejected the guest config (see ch.log)" >&2
  exit 1
fi
if rg -q 'VFS: Unable to mount root fs|Kernel panic' "$LOG" && ! rg -q 'norix micro-VM guest ready|Mounted root|Run /sbin/norix-init' "$LOG"; then
  echo "guest failed to mount/run rootfs (see ch.log)" >&2
  exit 1
fi
# timeout(124) = guest ran until killed — success. Segfault is failure.
if [[ "$rc" -eq 139 || "$rc" -eq 132 ]]; then
  echo "cloud-hypervisor crashed (rc=$rc)" >&2
  exit 1
fi
echo "microvm smoke OK (rc=$rc)"
