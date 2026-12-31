#!/usr/bin/env bash
# Builds norix-guest, the first program of a micro-VM, and prints its path (#391).
#   NORIX_GUEST_BIN="$(scripts/microvm/build-guest.sh)" cargo build --release   # in agent/
set -euo pipefail
cd "$(dirname "$0")/../../guest"
target="${NORIX_GUEST_TARGET:-$(uname -m)-unknown-linux-musl}"
rustup target add "$target" >&2
cargo build --release --locked --target "$target" >&2
echo "$PWD/target/$target/release/norix-guest"
