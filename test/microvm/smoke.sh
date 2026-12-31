#!/usr/bin/env bash
# Boots a real micro-VM with Cloud Hypervisor (#46, #471): image → disk → a guest that says that it is ready.
# Without KVM it only builds the disk, and says so. With NORIX_REQUIRE_KVM=1, that is a failure.
set -euo pipefail
cd "$(dirname "$0")/../.."

OUT="${NORIX_MICROVM_SMOKE_DIR:-/tmp/norix-microvm-smoke}"
mkdir -p "$OUT"
docker pull -q alpine:3.20
./scripts/microvm/oci-to-rootfs.sh alpine:3.20 "$OUT/demo.ext4" 256
./scripts/microvm/fetch.sh "$OUT"

if ! [[ -r /dev/kvm && -w /dev/kvm ]]; then
  echo "KVM not available: the disk was built, and no micro-VM was started" >&2
  [[ "${NORIX_REQUIRE_KVM:-0}" != 1 ]]
  exit
fi

LOG="$OUT/ch.log"
"$OUT/cloud-hypervisor" --version
"$OUT/cloud-hypervisor" --kernel "$OUT/vmlinux" --disk "path=$OUT/demo.ext4,image_type=raw" \
  --cpus boot=1 --memory size=256M --cmdline "console=ttyS0 root=/dev/vda rw init=/sbin/norix-init" \
  --serial tty --console off >"$LOG" 2>&1 </dev/null &
trap 'kill %1 2>/dev/null || true' EXIT
for _ in $(seq 100); do
  if grep -q "norix micro-VM guest ready" "$LOG"; then
    grep -m1 "Linux version" "$LOG"
    echo "the guest is ready"
    exit
  fi
  jobs -r | grep -q . || break
  sleep 0.2
done
tail -60 "$LOG" >&2
echo "the guest did not start" >&2
exit 1
