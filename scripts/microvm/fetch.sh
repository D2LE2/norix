#!/usr/bin/env bash
# Downloads the pinned Cloud Hypervisor and its guest kernel, and checks them (#461).
# Usage: fetch.sh [folder]     default: /opt/norix/microvm
set -euo pipefail

# ADR-011 says which versions work together. Change them only with test/microvm/measure.py.
CH_VERSION=v55.0
KERNEL_VERSION=ch-release-v7.2.8-20261223

DIR="${1:-/opt/norix/microvm}"
case "${NORIX_ARCH:-$(uname -m)}" in
  x86_64 | amd64)
    CH=cloud-hypervisor-static KERNEL=vmlinux-x86_64
    CH_SHA=ce7133bf535ed5a4e2a63ea1f26025445a5b1241f73ddfb81ff2fbcb2e803a59
    KERNEL_SHA=411c9a182248585659abd47edfdd5e385e712a2b6883353f7c0d594d0dfdff6c
    ;;
  aarch64 | arm64)
    CH=cloud-hypervisor-static-aarch64 KERNEL=Image-arm64
    CH_SHA=446de7552dacc83bc86d1137e7ffa7c2d204cdda4850eac4f2d2666d63c0f697
    KERNEL_SHA=deda10a095042b62036444d07548dc2ad39f580cb45f2f54caabc53698a7edc6
    ;;
  *) echo "no micro-VMs for $(uname -m)" >&2; exit 1 ;;
esac

fetch() { # url sha256 file
<<<<<<< HEAD
  if echo "$2  $3" | sha256sum -c --status 2>/dev/null; then
=======
  if [[ -f "$3" ]] && echo "$2  $3" | sha256sum -c --status; then
>>>>>>> feat/391-microvm-sandboxes
    return
  fi
  local new
  new="$(mktemp "$3.XXXXXX")"
  trap 'rm -f "$new"' RETURN
  curl -fsSL --retry 5 --retry-all-errors -o "$new" "$1"
  echo "$2  $new" | sha256sum -c --status || { echo "$1 is not the file that Norix knows" >&2; return 1; }
  chmod 755 "$new"
  mv -f "$new" "$3"
}

mkdir -p "$DIR"
fetch "https://github.com/cloud-hypervisor/cloud-hypervisor/releases/download/$CH_VERSION/$CH" "$CH_SHA" "$DIR/cloud-hypervisor"
fetch "https://github.com/cloud-hypervisor/linux/releases/download/$KERNEL_VERSION/$KERNEL" "$KERNEL_SHA" "$DIR/vmlinux"
echo "Cloud Hypervisor $CH_VERSION and the kernel $KERNEL_VERSION are in $DIR"
