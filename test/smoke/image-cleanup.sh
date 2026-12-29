#!/usr/bin/env bash
# The images that nobody needs (#732): five versions of an app with two kept. The CLI shows the other three
# and removes only them, and the app goes back to the oldest one without its registry.
#
#   test/smoke/image-cleanup.sh
#
# Runs a control plane and an agent on this host. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-55436}"
CP_PORT="${CP_PORT:-18327}"
REGISTRY_PORT="${REGISTRY_PORT:-18328}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-732-$$" REGISTRY="norix-smoke-732-registry-$$"
APP="127.0.0.1:$REGISTRY_PORT/web" FOREIGN="norix-smoke-732-foreign-$$:1" VOLUME="norix-smoke-732-$$"
CP_PID="" AGENT_PID="" PROJECT="" WORKLOAD=""

log() { printf '[images] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  for name in cp agent; do echo "--- $name log" >&2; tail -25 "$WORK/$name.log" >&2 || true; done
  exit 1
}
stop_agent() { kill -9 "$AGENT_PID" 2>/dev/null || true; wait "$AGENT_PID" 2>/dev/null || true; AGENT_PID=""; }
cleanup() {
  [[ -z "$AGENT_PID" ]] || stop_agent
  [[ -z "$CP_PID" ]] || { kill -9 "$CP_PID" 2>/dev/null || true; wait "$CP_PID" 2>/dev/null || true; }
  [[ -z "$WORKLOAD" ]] || docker ps -aq --filter "label=norix.workload_id=$WORKLOAD" | xargs -r docker rm -fv >/dev/null
  [[ -z "$PROJECT" ]] || docker network rm "norix-p-${PROJECT//-/}" >/dev/null 2>&1 || true
  docker rm -fv "$PG" "$REGISTRY" >/dev/null 2>&1 || true
  docker volume rm "$VOLUME" >/dev/null 2>&1 || true
  docker image rm "$FOREIGN" "$APP":{1..5} >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
built() { (cd "$ROOT/$1" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
[[ -n "${NORIX_AGENT_BIN:-}" ]] || NORIX_AGENT_BIN="$(built agent)"
[[ -n "${NORIX_CLI_BIN:-}" ]] || NORIX_CLI_BIN="$(built cli)"

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
docker run -d --name "$REGISTRY" -p "127.0.0.1:${REGISTRY_PORT}:5000" registry:2 >/dev/null
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 120); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null
wait_http_ok "http://127.0.0.1:$REGISTRY_PORT/v2/" 30
for version in 1 2 3 4 5; do
  printf 'FROM nginx:alpine\nRUN echo %s >/usr/share/nginx/html/index.html\n' "$version" | docker build -q -t "$APP:$version" - >/dev/null
  docker push -q "$APP:$version" >/dev/null
  docker image rm "$APP:$version" >/dev/null
done
# Not of Norix.
printf 'FROM scratch\nLABEL a=%s\n' "$$" | docker build -q -t "$FOREIGN" - >/dev/null
docker volume create "$VOLUME" >/dev/null

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
(cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_RELEASE_RETENTION=2 \
  NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
  "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"ImageCleanup1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
cli() { env NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
start_agent() {
  env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one \
    NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
  AGENT_PID=$!
}
start_agent
until_is t sql "select disk_total_mb > disk_free_mb and disk_free_mb > 0 from nodes where name='one' and status='online'"
log "the node says how large its disk is"

PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
answer() { curl -sf --max-time 5 "http://127.0.0.1:$(sql "select host_port from workload_replicas where workload_id='$WORKLOAD' and status='running'")"; }
WORKLOAD="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" --arg i "$APP:1" \
  '{workload:{projectId:$p, name:"web", imageOrSource:$i, runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:64, containerPort:80}}')" | jq -r .workload.id)"
for version in 1 2 3 4 5; do
  cli deploy --project "$PROJECT" --name web --workload-id "$WORKLOAD" --image "$APP:$version" >/dev/null
  until_is "$version" answer
done
there() { docker image ls --format '{{.Tag}}' "$APP" | sort | xargs; }
[[ "$(there)" == "1 2 3 4 5" ]] || fail "images: $(there)"

[[ "$(cli nodes clean one --dry-run)" == *"nothing to remove"* ]] || fail "an image of a moment ago is in the list: $(cli nodes clean one --dry-run)"
# As if the deployments were from yesterday.
stop_agent
jq '.images |= map_values(1)' "$WORK/agent/images.json" >"$WORK/book" && cat "$WORK/book" >"$WORK/agent/images.json"
start_agent
listed() { cli --output json nodes clean one "$@" | jq -r '[.cleanup.images[]? | select(.name | test("/web:")) | .name | split(":")[-1]] | sort | join(" ")'; }
until_is "1 2 3" listed --dry-run
[[ "$(cli --output json nodes clean one --dry-run)" != *"$FOREIGN"* ]] || fail "an image of somebody else is in the list"
[[ "$(there)" == "1 2 3 4 5" ]] || fail "the list removed something: $(there)"
log "the list has the three versions that nobody can go back to"

cli nodes clean one --yes
[[ "$(there)" == "4 5" ]] || fail "images after the cleanup: $(there)"
docker image inspect "$FOREIGN" >/dev/null || fail "an image of somebody else is gone"
docker volume inspect "$VOLUME" >/dev/null || fail "a volume is gone"
[[ "$(answer)" == 5 ]] || fail "the app does not answer"
log "OK only those three are gone"
until_is t sql "select disk_images_mb > 0 and disk_data_mb + disk_images_mb + disk_removable_mb < disk_total_mb from nodes where name='one'"
log "OK the node says what fills its disk"

docker rm -fv "$REGISTRY" >/dev/null
cli rollback --workload-id "$WORKLOAD" >/dev/null
until_is 4 answer
log "OK the app goes back to the oldest version, without its registry"

kill -9 "$CP_PID"; wait "$CP_PID" 2>/dev/null || true; CP_PID=""
sleep 3
[[ "$(there)" == "4 5" ]] || fail "without the panel, something was removed: $(there)"
log "OK without the panel nothing is removed"
