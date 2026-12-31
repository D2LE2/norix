#!/usr/bin/env bash
# Fetch a Firecracker-compatible ELF vmlinux (#51).
# Usage: fetch-firecracker-kernel.sh [output_path]
set -euo pipefail

OUT="${1:-images/kernel/firecracker/vmlinux}"
mkdir -p "$(dirname "$OUT")"

if [[ -f "$OUT" && -s "$OUT" ]]; then
  echo "kernel already present: $OUT ($(du -h "$OUT" | awk '{print $1}'))"
  exit 0
fi

# Pin: Firecracker CI vmlinux (virtio-blk + ext4). Override with NORIX_FIRECRACKER_KERNEL_URL.
URL="${NORIX_FIRECRACKER_KERNEL_URL:-https://s3.amazonaws.com/spec.ccfc.min/firecracker-ci/v1.5/x86_64/vmlinux-5.10.186}"

echo "fetching $URL"
curl -fsSL --retry 5 --retry-all-errors "$URL" -o "$OUT.tmp"
if [[ -z "${NORIX_FIRECRACKER_KERNEL_URL:-}" ]]; then
  echo "d63474d9d2be88c901e0c3a60e81667e743f0d2370b4ae83e038f23299d2df40  $OUT.tmp" | sha256sum -c --quiet -
fi
mv -f "$OUT.tmp" "$OUT"
echo "wrote $OUT ($(du -h "$OUT" | awk '{print $1}'))"
echo "hint: export NORIX_MICROVM_KERNEL=$OUT NORIX_MICROVM_HYPERVISOR=firecracker"
