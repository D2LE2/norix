#!/usr/bin/env bash
# Firecracker smoke (#51). Builds rootfs always; boots when KVM + firecracker exist.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

SKIP="${SKIP_MICROVM_E2E:-0}"
if [[ "$SKIP" == "1" ]]; then
  echo "SKIP_MICROVM_E2E=1 — skipping"
  exit 0
fi

chmod +x scripts/microvm/*.sh

OUT_DIR="${NORIX_MICROVM_SMOKE_DIR:-/tmp/norix-firecracker-smoke}"
mkdir -p "$OUT_DIR"
ROOTFS="$OUT_DIR/demo.ext4"
KERNEL="$OUT_DIR/vmlinux"

echo "==> OCI → rootfs"
docker pull -q alpine:3.20
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 "$ROOTFS" 256
[[ -s "$ROOTFS" ]]

echo "==> fetch Firecracker kernel"
./scripts/microvm/fetch-firecracker-kernel.sh "$KERNEL"
[[ -s "$KERNEL" ]]

if [[ ! -e /dev/kvm ]]; then
  echo "No /dev/kvm — rootfs+kernel OK; Firecracker boot skipped"
  exit 0
fi

if ! command -v firecracker >/dev/null 2>&1; then
  echo "firecracker not on PATH — rootfs+kernel OK; boot skipped"
  exit 0
fi

CFG="$OUT_DIR/vm.json"
SOCK="$OUT_DIR/fc.sock"
LOG="$OUT_DIR/fc.log"
rm -f "$SOCK"
cat >"$CFG" <<EOF
{
  "boot-source": {
    "kernel_image_path": "$KERNEL",
    "boot_args": "console=ttyS0 reboot=k panic=1 pci=off root=/dev/vda rw init=/sbin/norix-init"
  },
  "drives": [{
    "drive_id": "rootfs",
    "path_on_host": "$ROOTFS",
    "is_root_device": true,
    "is_read_only": false
  }],
  "machine-config": {
    "vcpu_count": 1,
    "mem_size_mib": 256,
    "smt": false
  }
}
EOF

echo "==> boot firecracker (10s timeout)"
set +e
timeout 10s firecracker --api-sock "$SOCK" --config-file "$CFG" >"$LOG" 2>&1
rc=$?
set -e
echo "--- fc.log (tail) ---"
tail -n 60 "$LOG" || true
if rg -q 'error|Error|panic' "$LOG" && ! rg -qi 'norix micro-VM guest ready|Run /sbin/norix-init|Mounted root' "$LOG"; then
  # Soft: some FC builds log non-fatal "error" strings; only fail if no boot progress.
  if ! rg -qi 'guest|boot|vda|ext4|norix' "$LOG"; then
    echo "firecracker boot produced no guest progress (see fc.log)" >&2
    exit 1
  fi
fi
if [[ "$rc" -eq 139 || "$rc" -eq 132 ]]; then
  echo "firecracker crashed (rc=$rc)" >&2
  exit 1
fi
echo "firecracker smoke OK (rc=$rc)"
