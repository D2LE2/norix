#!/usr/bin/env bash
# Convert an OCI/docker image into a bootable ext4 rootfs for Cloud Hypervisor (#46).
# Usage: oci-to-rootfs.sh <image> <output.ext4> [size_mb]
#
# Needs docker|nerdctl. Prefers host e2fsprogs + loop-mount; falls back to a
# privileged helper container with e2fsprogs when mkfs.ext4 is missing locally.
set -euo pipefail

IMAGE="${1:-}"
OUT="${2:-}"
SIZE_MB="${3:-512}"

if [[ -z "$IMAGE" || -z "$OUT" ]]; then
  echo "usage: $0 <image> <output.ext4> [size_mb]" >&2
  exit 2
fi

if ! command -v docker >/dev/null 2>&1 && ! command -v nerdctl >/dev/null 2>&1; then
  echo "docker or nerdctl required" >&2
  exit 1
fi
ENGINE=docker
command -v docker >/dev/null 2>&1 || ENGINE=nerdctl

as_root() {
  if [[ "$(id -u)" -eq 0 ]]; then
    "$@"
  elif command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
    sudo "$@"
  else
    "$@"
  fi
}

export_tree() {
  local tree="$1"
  mkdir -p "$tree"
  local name="norix-rootfs-$$-$RANDOM"
  local cid
  cid="$("$ENGINE" create --name "$name" "$IMAGE" true 2>/dev/null \
    || "$ENGINE" create --name "$name" "$IMAGE")"
  "$ENGINE" export "$cid" -o "$WORKDIR/rootfs.tar"
  "$ENGINE" rm -f "$cid" >/dev/null || true
  tar -xf "$WORKDIR/rootfs.tar" -C "$tree"
  # Always install Norix PID 1. Container images often ship /sbin/init → openrc/systemd
  # which fails without a full distro userspace; smoke/agent use init=/sbin/norix-init.
  mkdir -p "$tree/sbin"
  cat >"$tree/sbin/norix-init" <<'INIT'
#!/bin/sh
mount -t proc proc /proc 2>/dev/null || true
mount -t sysfs sysfs /sys 2>/dev/null || true
mount -t devtmpfs devtmpfs /dev 2>/dev/null || true
echo "norix micro-VM guest ready" >&2
if [ -x /bin/sh ]; then
  exec /bin/sh -c 'while true; do sleep 3600; done'
fi
exec /bin/sleep infinity
INIT
  chmod 755 "$tree/sbin/norix-init"
}

pack_ext4_host() {
  local tree="$1"
  mkdir -p "$(dirname "$OUT")"
  rm -f "$OUT"
  truncate -s "${SIZE_MB}M" "$OUT"
  as_root mkfs.ext4 -q -F "$OUT"
  as_root mount -o loop "$OUT" "$WORKDIR/mnt"
  if command -v rsync >/dev/null 2>&1; then
    as_root rsync -aH --delete "$tree"/ "$WORKDIR/mnt"/
  else
    as_root tar -C "$tree" -cf - . | as_root tar -C "$WORKDIR/mnt" -xf -
  fi
  as_root umount "$WORKDIR/mnt"
  if [[ "$(id -u)" -ne 0 ]]; then
    as_root chown "$(id -u):$(id -g)" "$OUT" 2>/dev/null || true
  fi
}

pack_ext4_docker() {
  local tree="$1"
  # Helper image packs the exported tree (bind-mounted) into ext4 without host e2fsprogs.
  mkdir -p "$(dirname "$OUT")"
  rm -f "$OUT"
  truncate -s "${SIZE_MB}M" "$OUT"
  "$ENGINE" run --rm --privileged \
    -v "$tree:/tree:ro" \
    -v "$(cd "$(dirname "$OUT")" && pwd):/out" \
    alpine:3.20 \
    sh -c "
      set -e
      apk add --no-cache e2fsprogs rsync >/dev/null
      mkfs.ext4 -q -F /out/$(basename "$OUT")
      mkdir -p /mnt
      mount -o loop /out/$(basename "$OUT") /mnt
      rsync -aH --delete /tree/ /mnt/
      umount /mnt
    "
}

WORKDIR="$(mktemp -d "${TMPDIR:-/tmp}/norix-oci-rootfs.XXXXXX")"
cleanup() {
  if mountpoint -q "$WORKDIR/mnt" 2>/dev/null; then
    as_root umount "$WORKDIR/mnt" 2>/dev/null || true
  fi
  rm -rf "$WORKDIR"
}
trap cleanup EXIT

mkdir -p "$WORKDIR/mnt" "$WORKDIR/tree"
export_tree "$WORKDIR/tree"

if command -v mkfs.ext4 >/dev/null 2>&1; then
  pack_ext4_host "$WORKDIR/tree"
else
  echo "host mkfs.ext4 missing — using privileged docker helper" >&2
  pack_ext4_docker "$WORKDIR/tree"
fi

echo "wrote $OUT ($(du -h "$OUT" | awk '{print $1}')) from $IMAGE"
