#!/usr/bin/env bash
# Bring up the local Norix lab (containers only). Does NOT start CP / UI / agent.
#
# Default stack: postgres + pebble + caddy + registry (zot).
# Usage:
#   ./scripts/dev-up.sh
#   ./scripts/dev-up.sh --no-registry
#   ./scripts/dev-up.sh --no-migrate
#   ./scripts/dev-up.sh --minimal          # postgres only
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

COMPOSE_FILE="deploy/norix/docker-compose.yml"
ENV_FILE=".env"
CP_ENV="control-plane/.env"
WITH_REGISTRY=1
WITH_EDGE=1
WITH_MIGRATE=1
MINIMAL=0

usage() {
  cat <<'EOF'
Bring up the local Norix lab (containers only). Does NOT start CP / UI / agent.

Default stack: postgres + pebble + caddy + registry (zot).
Usage:
  ./scripts/dev-up.sh
  ./scripts/dev-up.sh --no-registry
  ./scripts/dev-up.sh --no-migrate
  ./scripts/dev-up.sh --minimal          # postgres only
EOF
  exit 0
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --no-registry) WITH_REGISTRY=0; shift ;;
    --no-migrate) WITH_MIGRATE=0; shift ;;
    --minimal) MINIMAL=1; WITH_REGISTRY=0; WITH_EDGE=0; shift ;;
    -h|--help) usage ;;
    *) echo "error: unknown flag: $1 (try --help)" >&2; exit 2 ;;
  esac
done

log() { printf '%s\n' "$*"; }
warn() { printf 'warn: %s\n' "$*" >&2; }
fail() { printf 'error: %s\n' "$*" >&2; exit 1; }

have() { command -v "$1" >/dev/null 2>&1; }

# --- env bootstrap ----------------------------------------------------------

ensure_env_file() {
  local dest="$1" src="$2"
  if [[ ! -f "$dest" ]]; then
    [[ -f "$src" ]] || fail "missing $src"
    cp "$src" "$dest"
    log "created $dest from $(basename "$src")"
  fi
}

ensure_env_file "$ENV_FILE" ".env.example"
ensure_env_file "$CP_ENV" "control-plane/.env.example"
ensure_env_file "web/.env" "web/.env.example"

# Stable local AES key if still empty (do not rotate an existing key).
if grep -qE '^NORIX_BUILD_SECRETS_KEY=\s*$' "$CP_ENV" 2>/dev/null \
  || ! grep -qE '^NORIX_BUILD_SECRETS_KEY=' "$CP_ENV" 2>/dev/null; then
  if have openssl; then
    key="$(openssl rand -hex 32)"
    if grep -qE '^NORIX_BUILD_SECRETS_KEY=' "$CP_ENV"; then
      # portable in-place: rewrite file
      tmp="$(mktemp)"
      sed "s|^NORIX_BUILD_SECRETS_KEY=.*|NORIX_BUILD_SECRETS_KEY=${key}|" "$CP_ENV" >"$tmp"
      mv "$tmp" "$CP_ENV"
    else
      printf '\nNORIX_BUILD_SECRETS_KEY=%s\n' "$key" >>"$CP_ENV"
    fi
    log "wrote NORIX_BUILD_SECRETS_KEY into $CP_ENV"
  else
    warn "openssl missing; set NORIX_BUILD_SECRETS_KEY or NORIX_ALLOW_INSECURE_DEV_SECRETS=1 in $CP_ENV"
  fi
fi

# Point host CP at the lab registry / edge when we bring those up.
set_cp_kv() {
  local key="$1" value="$2"
  if grep -qE "^${key}=" "$CP_ENV"; then
    tmp="$(mktemp)"
    sed "s|^${key}=.*|${key}=${value}|" "$CP_ENV" >"$tmp"
    mv "$tmp" "$CP_ENV"
  else
    printf '\n%s=%s\n' "$key" "$value" >>"$CP_ENV"
  fi
}

if [[ "$WITH_REGISTRY" -eq 1 ]]; then
  set_cp_kv NORIX_REGISTRY "127.0.0.1:5000"
fi
if [[ "$WITH_EDGE" -eq 1 ]]; then
  set_cp_kv NORIX_CADDY_ADMIN_URL "http://127.0.0.1:2019"
  set_cp_kv NORIX_EDGE_HTTPS_PORT "8443"
  set_cp_kv NORIX_EDGE_UPSTREAM_HOST "host.docker.internal"
  set_cp_kv NORIX_ACME_CA "https://pebble:14000/dir"
fi

# --- preflight --------------------------------------------------------------

have docker || fail "docker is required (Engine + Compose plugin)"
docker info >/dev/null 2>&1 || fail "cannot talk to Docker daemon (is it running?)"
docker compose version >/dev/null 2>&1 || fail "docker compose plugin required"

log "preflight: Docker OK"

if [[ ! -S /var/run/docker.sock ]]; then
  warn "no /var/run/docker.sock — agent builds/deploys will be degraded"
else
  log "preflight: docker.sock present"
fi

if have wasmtime; then
  log "preflight: wasmtime $(wasmtime --version 2>/dev/null | head -1)"
else
  warn "wasmtime not on PATH — Wasm workloads stage-only / skip (#47)"
fi

if [[ -e /dev/kvm ]] && [[ -r /dev/kvm ]]; then
  log "preflight: /dev/kvm readable"
else
  warn "/dev/kvm missing or unreadable — micro-VM / Firecracker sandboxes unavailable"
fi

if have cloud-hypervisor || have firecracker; then
  log "preflight: hypervisor binary present"
else
  warn "cloud-hypervisor/firecracker not on PATH — micro-VM isolation unavailable"
fi

if have wg && have wg-quick; then
  log "preflight: WireGuard tools present"
else
  warn "wg/wg-quick missing — mesh apply will stay configs-only / degraded (#48)"
fi

# --- compose ----------------------------------------------------------------

compose() {
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

services=(postgres)
if [[ "$MINIMAL" -eq 0 ]]; then
  services+=(pebble caddy)
fi

# Free ports held by the older deploy/caddy-pebble lab container name.
for old in norix-caddy; do
  if docker ps -q -f "name=^/${old}$" 2>/dev/null | grep -q .; then
    warn "stopping leftover container ${old} (frees :2019 / :80 / :443 for lab caddy)"
    docker stop "$old" >/dev/null
    docker rm "$old" >/dev/null 2>&1 || true
  fi
done

if [[ "$WITH_REGISTRY" -eq 1 ]]; then
  log "starting: ${services[*]} + registry"
  if ! compose --profile registry up -d "${services[@]}" registry; then
    fail "compose up failed — check port binds (2019/8088/8443/5000/5432). Tear down with ./scripts/dev-down.sh"
  fi
else
  log "starting: ${services[*]}"
  if ! compose up -d "${services[@]}"; then
    fail "compose up failed — check port binds. Tear down with ./scripts/dev-down.sh"
  fi
fi

# Wait for Postgres
log "waiting for postgres…"
for _ in $(seq 1 60); do
  if compose exec -T postgres pg_isready -U norix -d norix >/dev/null 2>&1; then
    break
  fi
  sleep 1
done
compose exec -T postgres pg_isready -U norix -d norix >/dev/null \
  || fail "postgres did not become ready"

log "postgres ready on 127.0.0.1:5432"

# After a partial failed bind (port conflict), Caddy can be "running" with no host ports.
if [[ "$WITH_EDGE" -eq 1 ]]; then
  if ! curl -sf --max-time 2 "http://127.0.0.1:2019/config/" >/dev/null 2>&1; then
    warn "Caddy admin :2019 not reachable — recreating caddy"
    compose up -d --force-recreate caddy
    sleep 1
    curl -sf --max-time 3 "http://127.0.0.1:2019/config/" >/dev/null \
      || fail "Caddy admin still unreachable on :2019"
  fi
  log "caddy admin OK on 127.0.0.1:2019"
fi

if [[ "$WITH_MIGRATE" -eq 1 ]]; then
  if have go; then
    log "applying migrations (go run -migrate-only)…"
    (
      cd "$ROOT/control-plane"
      set -a
      # shellcheck disable=SC1091
      . "./.env"
      set +a
      go run ./cmd/server -migrate-only
    )
  else
    warn "go not on PATH — skip migrate; run: cd control-plane && go run ./cmd/server -migrate-only"
  fi
fi

# --- summary ----------------------------------------------------------------

cat <<EOF

Lab is up (containers only — start CP / UI / agent yourself):

  Postgres   127.0.0.1:5432
$([ "$WITH_EDGE" -eq 1 ] && printf '  Caddy      http://127.0.0.1:8088  https://127.0.0.1:8443  admin :2019\n  Pebble     https://127.0.0.1:14000/dir (ACME test CA)\n' || true)
$([ "$WITH_REGISTRY" -eq 1 ] && printf '  Registry   127.0.0.1:5000 (zot)\n' || true)

Next (separate terminals):

  cd control-plane && set -a && . ./.env && set +a && go run ./cmd/server
  cd web && npm install && npm run dev -- --host 127.0.0.1 --port 5173
  # agent: UI → Nodes → join token, then cargo run in agent/

Smoke:
  curl -sf http://127.0.0.1:8080/healthz   # after CP is up
  docker compose --env-file .env -f deploy/norix/docker-compose.yml ps

Tear down: ./scripts/dev-down.sh
EOF
