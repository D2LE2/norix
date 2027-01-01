#!/bin/sh
# Rust, with what checks the code. sh rust.sh <project-id>
exec norix sandbox template build --project "$1" --name rust-tools --from image:rust:1.88-alpine \
  --memory-mb 2048 --disk-mb 4096 --allow static.rust-lang.org:443 \
  --run "rustup component add clippy rustfmt" \
  --run "cargo new --quiet /tmp/a && cd /tmp/a && cargo clippy --quiet && cargo run --quiet && rm -r /tmp/a"
