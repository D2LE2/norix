#!/usr/bin/env bash
# Fetch a Cloud Hypervisor–compatible guest kernel + initramfs (#46).
# Usage: fetch-kernel.sh [kernel_out] [initramfs_out]
#
# Alpine linux-virt ships a bzImage whose virtio-blk driver is a module, so we
# also build a tiny initramfs that loads those modules and switches to /dev/vda.
# If images/kernel/v54/vmlinux already exists (CH-built, virtio built-in), we
# copy it and skip initramfs.
set -euo pipefail

OUT="${1:-images/kernel/v54/vmlinux}"
INITRD_OUT="${2:-${OUT%/*}/initramfs.cpio.gz}"
mkdir -p "$(dirname "$OUT")" "$(dirname "$INITRD_OUT")"

if [[ -f "$OUT" && -s "$OUT" ]]; then
  echo "kernel already present: $OUT ($(du -h "$OUT" | awk '{print $1}'))"
  # Still ensure initrd path exists as empty marker when using built-in virtio kernels.
  if [[ ! -f "$INITRD_OUT" ]]; then
    : >"$INITRD_OUT.empty"
    echo "no initramfs needed (using existing kernel)"
  fi
  exit 0
fi

if [[ -n "${NORIX_MICROVM_KERNEL_URL:-}" ]]; then
  echo "fetching $NORIX_MICROVM_KERNEL_URL"
  curl -fsSL "$NORIX_MICROVM_KERNEL_URL" -o "$OUT.tmp"
  mv -f "$OUT.tmp" "$OUT"
  echo "wrote $OUT ($(du -h "$OUT" | awk '{print $1}'))"
  exit 0
fi

TMP="$(mktemp -d "${TMPDIR:-/tmp}/norix-kernel.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

ALPINE_SERIES="${NORIX_ALPINE_SERIES:-v3.20}"
PKG_VER="${NORIX_ALPINE_LINUX_VIRT_VER:-6.6.142-r0}"
ARCH="${NORIX_KERNEL_ARCH:-x86_64}"
PKG_URL="https://dl-cdn.alpinelinux.org/alpine/${ALPINE_SERIES}/main/${ARCH}/linux-virt-${PKG_VER}.apk"

echo "fetching $PKG_URL"
curl -fsSL "$PKG_URL" -o "$TMP/linux-virt.apk"
tar -xzf "$TMP/linux-virt.apk" -C "$TMP" 2>/dev/null || tar -xf "$TMP/linux-virt.apk" -C "$TMP"
KERNEL_SRC="$(find "$TMP" -type f \( -name 'vmlinuz-virt' -o -name 'vmlinuz' \) | head -n1 || true)"
if [[ -z "$KERNEL_SRC" ]]; then
  echo "could not find vmlinuz in alpine linux-virt package" >&2
  find "$TMP" -type f | head -50 >&2
  exit 1
fi
cp -f "$KERNEL_SRC" "$OUT"

# Build initramfs with virtio + ext4 modules from the same package.
MODROOT="$(find "$TMP/lib/modules" -mindepth 1 -maxdepth 1 -type d | head -n1 || true)"
INITDIR="$TMP/initrd"
mkdir -p "$INITDIR/bin" "$INITDIR/dev" "$INITDIR/proc" "$INITDIR/sys" "$INITDIR/newroot"
if [[ -n "$MODROOT" ]]; then
  mkdir -p "$INITDIR/lib/modules"
  # Copy the whole module tree (small enough for CI) so depmod/modprobe paths work.
  cp -a "$MODROOT" "$INITDIR/lib/modules/"
fi

# Busybox from alpine for the initramfs shell (optional — fall back to static sh if missing).
if command -v docker >/dev/null 2>&1; then
  CID="$(docker create alpine:3.20 /bin/true)"
  docker cp "$CID:/bin/busybox" "$INITDIR/bin/busybox" 2>/dev/null || true
  docker rm -f "$CID" >/dev/null || true
fi
if [[ -x "$INITDIR/bin/busybox" ]]; then
  for applet in sh mount mkdir modprobe ls sleep; do
    ln -sf busybox "$INITDIR/bin/$applet"
  done
fi

cat >"$INITDIR/init" <<'INIT'
#!/bin/sh
mount -t proc proc /proc 2>/dev/null || true
mount -t sysfs sysfs /sys 2>/dev/null || true
mount -t devtmpfs devtmpfs /dev 2>/dev/null || true
# Load virtio block stack when built as modules (Alpine linux-virt).
for m in virtio virtio_ring virtio_pci virtio_mmio virtio_blk ext4; do
  modprobe "$m" 2>/dev/null || true
done
# Wait briefly for /dev/vda.
i=0
while [ "$i" -lt 50 ]; do
  [ -b /dev/vda ] && break
  i=$((i + 1))
  sleep 0.1
done
if mount -t ext4 /dev/vda /newroot 2>/dev/null || mount /dev/vda /newroot 2>/dev/null; then
  exec switch_root /newroot /sbin/norix-init 2>/dev/null \
    || exec switch_root /newroot /sbin/init 2>/dev/null \
    || exec switch_root /newroot /bin/sh
fi
echo "norix initramfs: failed to mount /dev/vda" >&2
exec sh
INIT
chmod 755 "$INITDIR/init"

(
  cd "$INITDIR"
  find . | cpio -o -H newc 2>/dev/null | gzip -9
) >"$INITRD_OUT"

echo "wrote $OUT ($(du -h "$OUT" | awk '{print $1}')) from alpine linux-virt ${PKG_VER}"
echo "wrote $INITRD_OUT ($(du -h "$INITRD_OUT" | awk '{print $1}'))"
