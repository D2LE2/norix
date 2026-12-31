# Norix node agent — for remote workers or optional compose profile.
FROM rust:1.88-bookworm AS build
WORKDIR /src
COPY guest /guest
RUN rustup target add "$(uname -m)-unknown-linux-musl" \
    && cargo build --release --locked --manifest-path /guest/Cargo.toml --target "$(uname -m)-unknown-linux-musl" \
    && cp "/guest/target/$(uname -m)-unknown-linux-musl/release/norix-guest" /norix-guest
COPY agent/Cargo.toml agent/Cargo.lock agent/build.rs ./
COPY agent/src ./src
# Part of the binary (`norix-agent uninstall`).
COPY scripts/uninstall-agent.sh /scripts/uninstall-agent.sh
RUN NORIX_GUEST_BIN=/norix-guest cargo build --release

FROM debian:bookworm-slim
# A fixed version: the install script of Railpack asks the GitHub API for the latest one, and GitHub
# refuses when an address asks too often. Then Norix could not be installed (#518).
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl git openssh-client \
    && rm -rf /var/lib/apt/lists/*
RUN set -eu; version=0.46.2; arch="$(uname -m)"; \
    case "$arch" in \
      x86_64) sum=95342c705a29a0bed31108d03726dbdfb9d4e128464926e13430ce2cf3ebca6c ;; \
      aarch64) arch=arm64; sum=0b78b33ae8c3331a8442a0956959dea3b5febda0de1525d8c088c7544c779984 ;; \
      *) echo "no Railpack for $arch" >&2; exit 1 ;; \
    esac; \
    curl -fsSL --retry 5 --retry-all-errors -o /tmp/railpack.tar.gz \
      "https://github.com/railwayapp/railpack/releases/download/v${version}/railpack-v${version}-${arch}-unknown-linux-musl.tar.gz"; \
    echo "$sum  /tmp/railpack.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/railpack.tar.gz -C /usr/local/bin railpack; \
    rm /tmp/railpack.tar.gz; railpack --version
COPY --from=docker:27-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=build /src/target/release/norix-agent /usr/local/bin/norix-agent
WORKDIR /var/lib/norix-agent
ENTRYPOINT ["norix-agent"]
