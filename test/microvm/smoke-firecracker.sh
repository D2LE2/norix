#!/usr/bin/env bash
# Boots a micro-VM with Firecracker (#51), after smoke.sh. It is frozen: this only says that it still starts.
set -euo pipefail
cd "$(dirname "$0")/../.."

OUT="${NORIX_MICROVM_SMOKE_DIR:-/tmp/norix-microvm-smoke}"
./scripts/microvm/fetch-firecracker-kernel.sh "$OUT/vmlinux-firecracker"
if ! [[ -r /dev/kvm && -w /dev/kvm ]] || ! command -v firecracker >/dev/null; then
  echo "it needs KVM and firecracker in the PATH: no micro-VM was started" >&2
  [[ "${NORIX_REQUIRE_KVM:-0}" != 1 ]]
  exit
fi

LOG="$OUT/fc.log"
cat >"$OUT/fc.json" <<JSON
{
  "boot-source": {
    "kernel_image_path": "$OUT/vmlinux-firecracker",
    "boot_args": "console=ttyS0 reboot=k panic=1 pci=off root=/dev/vda rw init=/sbin/norix-init"
  },
  "drives": [{"drive_id": "rootfs", "path_on_host": "$OUT/demo.ext4", "is_root_device": true, "is_read_only": false}],
  "machine-config": {"vcpu_count": 1, "mem_size_mib": 256, "smt": false}
}
JSON
firecracker --version | head -1
rm -f "$OUT/fc.sock"
firecracker --api-sock "$OUT/fc.sock" --config-file "$OUT/fc.json" >"$LOG" 2>&1 </dev/null &
trap 'kill %1 2>/dev/null || true' EXIT
for _ in $(seq 100); do
  if grep -qF "it's \$5 from /srv: two  spaces" "$LOG"; then
    echo "the guest runs the program of its image"
    exit
  fi
  jobs -r | grep -q . || break
  sleep 0.2
done
tail -60 "$LOG" >&2
echo "the guest did not start" >&2
exit 1
