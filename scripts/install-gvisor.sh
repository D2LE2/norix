#!/usr/bin/env bash
# Installs gVisor on a node and connects it with Docker, for the sandboxes (#389). Run it as root.
#
#   sudo scripts/install-gvisor.sh
#
# It can run again: it changes only what is missing. Docker reads its new configuration without a restart, so
# the containers keep running. Then restart the agent: it tests gVisor before it offers it.
set -euo pipefail

VERSION=20261229.0
SHA512_x86_64=f3e2c883e2b62cfebc322c339501d77f78f554542a8f39161638f835b7bcea2d24ced2cbce61b6f3b9bf754bf46e9ff452fbb1cdf7e9f9e8a4bf5dac0327c16e
SHA512_aarch64=f7273f6317a063f21c61b607ab50a6dcac8ef180f6af0b6bfe43eabdf8d4d98f5eaa0fcfa41a5a80369394d2dc5103d8efa023cf812cef44aa16ae8e24509714
DIR=/opt/norix-gvisor
CONFIG=/etc/docker/daemon.json

die() { echo "error: $*" >&2; exit 1; }
[[ "$(id -u)" == 0 ]] || die "run it as root"
for tool in curl sha512sum tar bzip2 python3 docker; do command -v "$tool" >/dev/null || die "$tool is missing"; done
arch="$(uname -m)" sum_name="SHA512_$(uname -m)"
[[ -n "${!sum_name:-}" ]] || die "gVisor does not run on $arch"

if [[ "$("$DIR/runsc" --version 2>/dev/null || true)" != *"$VERSION"* ]]; then
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT
  curl -fsSL --retry 3 -o "$work/gvisor.tar.bz2" "https://storage.googleapis.com/gvisor/releases/release/$VERSION/$arch/gvisor.tar.bz2"
  echo "${!sum_name}  $work/gvisor.tar.bz2" | sha512sum -c --quiet || die "the download is not the expected one"
  mkdir "$work/new"
  tar -xjf "$work/gvisor.tar.bz2" -C "$work/new" --no-same-owner
  chmod 755 "$work/new"
  # A sandbox that is running has the old files open.
  rm -rf "$DIR.old"
  if [[ -e "$DIR" ]]; then mv "$DIR" "$DIR.old"; fi
  mv "$work/new" "$DIR"
  rm -rf "$DIR.old"
fi

# --overlay2=none: without it, a sandbox loses its files when it stops.
python3 - "$CONFIG" "$DIR/runsc" <<'PY'
import json, os, sys

path, runsc = sys.argv[1:]
config = {}
if os.path.exists(path) and os.path.getsize(path):
    with open(path) as file:
        config = json.load(file)
config.setdefault("runtimes", {})["runsc"] = {"path": runsc, "runtimeArgs": ["--overlay2=none"]}
os.makedirs(os.path.dirname(path), exist_ok=True)
with open(path + ".norix", "w") as file:
    json.dump(config, file, indent=2)
    file.write("\n")
os.replace(path + ".norix", path)
PY
if [[ -d /run/systemd/system ]]; then systemctl reload docker; else kill -HUP "$(pidof dockerd)"; fi
for _ in 1 2 3 4 5; do
  if docker info --format '{{json .Runtimes}}' | grep -q '"runsc"'; then
    echo "gVisor $VERSION is ready. Restart the agent: systemctl restart norix-agent"
    exit 0
  fi
  sleep 1
done
die "Docker does not have the new runtime: look at $CONFIG"
