#!/usr/bin/env bash
# Node that returns (#501): a server goes down, its app moves to another one, and the server comes back.
# The old container must go away, but only when the new one runs. Then the app is deleted with the
# old server down: it must stay in the list until that server confirms. At the end, the CLI empties the
# second server and removes it from Norix (#345).
#
#   test/smoke/node-returns.sh
#
# Runs the control plane and two agents on this host. The second agent has its own Docker, in a
# privileged container. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

IMAGE=nginx:alpine
PG_PORT="${PG_PORT:-15435}"
CP_PORT="${CP_PORT:-18320}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

for tool in docker jq curl openssl; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-501-$$" DIND="norix-smoke-501-docker-$$"
CP_PID="" PROJECT="" WORKLOAD=""
declare -A AGENT_PID=() JOIN=()

log() { printf '[node-returns] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  echo "replica: $(replica 2>&1 || true) $(why 2>&1 || true)" >&2
  for name in one two cp; do
    echo "--- $name log" >&2
    grep -v 'applying network plan' "$WORK/$name.log" 2>/dev/null | tail -25 >&2 || true
  done
  exit 1
}
# The Docker of each server.
on() { if [[ "$1" == one ]]; then docker "${@:2}"; else docker exec "$DIND" docker "${@:2}"; fi; }
stop_agent() { kill -9 "${AGENT_PID[$1]}" 2>/dev/null || true; wait "${AGENT_PID[$1]}" 2>/dev/null || true; unset "AGENT_PID[$1]"; }
cleanup() {
  local name
  for name in "${!AGENT_PID[@]}"; do stop_agent "$name"; done
  [[ -z "$CP_PID" ]] || { kill -9 "$CP_PID" 2>/dev/null || true; wait "$CP_PID" 2>/dev/null || true; }
  [[ -z "$WORKLOAD" ]] || docker ps -aq --filter "label=norix.workload_id=$WORKLOAD" | xargs -r docker rm -fv >/dev/null
  [[ -z "$PROJECT" ]] || docker network rm "norix-p-${PROJECT//-/}" >/dev/null 2>&1 || true
  docker rm -fv "$PG" "$DIND" >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
if [[ -z "${NORIX_AGENT_BIN:-}" ]]; then
  NORIX_AGENT_BIN="$(cd "$ROOT/agent" && cargo build --message-format=json-render-diagnostics \
    | jq -r 'select(.executable != null) | .executable' | tail -1)"
fi

if [[ -z "${NORIX_CLI_BIN:-}" ]]; then
  NORIX_CLI_BIN="$(cd "$ROOT/cli" && cargo build --message-format=json-render-diagnostics \
    | jq -r 'select(.executable != null) | .executable' | tail -1)"
fi

mkdir "$WORK/run"
docker run -d --privileged --name "$DIND" -v "$WORK/run:/sock" docker:29-dind \
  dockerd --host=unix:///var/run/docker.sock --host=unix:///sock/docker.sock --group "$(id -g)" >/dev/null
docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 200); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null
docker image inspect "$IMAGE" >/dev/null 2>&1 || docker pull -q "$IMAGE" >/dev/null
docker_ready() { on two info -f ok; }
until_is ok docker_ready
docker save "$IMAGE" | docker exec -i "$DIND" docker load -q >/dev/null

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
(cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none \
  NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
  NORIX_SANDBOX_WARM_POOL_SIZE=0 NORIX_NODE_STALE_SECS=10 NORIX_DELETE_ORPHAN_AFTER=3s \
  "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"NodeReturns1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }

start_agent() {
  local name="$1" docker_env=()
  [[ "$name" == one ]] || docker_env=("DOCKER_HOST=unix://$WORK/run/docker.sock")
  env "${docker_env[@]}" NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="${JOIN[$name]}" \
    NORIX_NODE_NAME="$name" NORIX_AGENT_WORKDIR="$WORK/agent-$name" NORIX_HEARTBEAT_SECS=1 \
    "$NORIX_AGENT_BIN" >>"$WORK/$name.log" 2>&1 &
  AGENT_PID[$name]=$!
}
node_status() { sql "select status from nodes where name='$1'"; }
for name in one two; do
  JOIN[$name]="$(rpc AgentService/CreateJoinToken "{\"nodeName\":\"$name\",\"ttlSeconds\":3600}" | jq -r .token)"
  start_agent "$name"
  until_is online node_status "$name"
done

PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
# Checked inside the container: the ports of the second Docker are not on this host.
PROBE='{"readiness":{"type":"exec","command":["wget","-qO/dev/null","http://127.0.0.1"]}}'
WORKLOAD_JSON="$(jq -nc --arg p "$PROJECT" --arg i "$IMAGE" --arg probe "$PROBE" '{projectId:$p, name:"moves",
  imageOrSource:$i, runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:64, containerPort:80, probeSpecJson:$probe}')"
WORKLOAD="$(rpc WorkloadService/CreateWorkload "{\"workload\":$WORKLOAD_JSON}" | jq -r .workload.id)"
# CreateWorkload does not store the probe (#373).
rpc WorkloadService/UpdateWorkload "$(jq -nc --argjson w "$WORKLOAD_JSON" --arg id "$WORKLOAD" '{workload:($w+{id:$id})}')" >/dev/null
rpc WorkloadService/Deploy "$(jq -nc --argjson w "$WORKLOAD_JSON" --arg id "$WORKLOAD" \
  '{workload:($w+{id:$id}),containerPort:80}')" >/dev/null

# Why a replica is not ready.
why() { sql "select coalesce(last_error,'')||' '||probe_status from workload_replicas where workload_id='$WORKLOAD'"; }
replica() { sql "select n.name||' '||r.status from workload_replicas r join nodes n on n.id=r.assigned_node_id where r.workload_id='$WORKLOAD'"; }
running() { on "$1" ps -q --filter "label=norix.workload_id=$WORKLOAD" | wc -l | tr -d ' '; }
placed() { replica | grep -cE ' running$'; }
until_is 1 placed
OLD="$(replica | cut -d' ' -f1)"; NEW=one; [[ "$OLD" == two ]] || NEW=two
# A few more heartbeats: the state must not change.
sleep 6
until_is 1 running "$OLD"
[[ "$(running "$NEW")" == 0 ]] || fail "first deploy: $(replica)"
[[ "$(replica)" == "$OLD running" ]] || fail "the app is not stable: $(replica)"
log "app on server $OLD"

stop_agent "$OLD"
until_is "$NEW running" replica
[[ "$(running "$OLD")" == 1 ]] || fail "the test needs the old container to survive"
log "server $OLD is down: app moved to $NEW, the old container still runs"

start_agent "$OLD"
until_is 0 running "$OLD"
until_is 1 running "$NEW"
[[ "$(replica)" == "$NEW running" ]] || fail "the new copy changed: $(replica)"
log "OK server $OLD is back: only the copy on $NEW is left"

# The same again, but the app is deleted before the server returns.
stop_agent "$NEW"
until_is "$OLD running" replica
rpc WorkloadService/DeleteWorkload "{\"id\":\"$WORKLOAD\"}" >/dev/null
until_is 0 running "$OLD"
listed() { rpc WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" | jq -r --arg id "$WORKLOAD" '[.workloads[]? | select(.id == $id) | .status] | first // "gone"'; }
until_is orphaned listed
[[ "$(running "$NEW")" == 1 ]] || fail "the copy on $NEW disappeared without its agent"
log "OK deleted with server $NEW down: shown as orphaned, its container still runs"
start_agent "$NEW"
until_is gone listed
[[ "$(running "$NEW")" == 0 ]] || fail "the app is gone from the list but still runs on $NEW"
log "OK server $NEW is back: container removed, app gone from the list"

# The CLI against the real control plane: cordon, drain and remove a server.
cli() { env NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
state() { sql "select cordoned||' '||draining from nodes where name='two'"; }
cli nodes cordon two >/dev/null
[[ "$(state)" == "true false" ]] || fail "cordon: $(state)"
cli nodes uncordon two >/dev/null
[[ "$(state)" == "false false" ]] || fail "uncordon: $(state)"

cli nodes cordon one >/dev/null
WORKLOAD="$(cli deploy --project "$PROJECT" --name leaves --image "$IMAGE" --output json >"$WORK/deploy.json" \
  && sql "select id from workloads where name='leaves'")"
# The CLI has no option for the probe, and the default one looks at a port of this host: on "two" it
# always fails, so without this the test depends on seeing the first moment of the container.
LEAVES="$(jq -nc --argjson w "$WORKLOAD_JSON" --arg id "$WORKLOAD" '$w+{id:$id, name:"leaves"}')"
rpc WorkloadService/UpdateWorkload "{\"workload\":$LEAVES}" >/dev/null
rpc WorkloadService/Deploy "{\"workload\":$LEAVES,\"containerPort\":80}" >/dev/null
until_is "two running" replica
sleep 6
[[ "$(replica)" == "two running" ]] || fail "the app is not stable: $(replica)"
cli nodes uncordon one >/dev/null
if cli nodes delete two --yes 2>"$WORK/delete.err"; then fail "a server with an app was removed"; fi
grep -q leaves "$WORK/delete.err" || fail "the error does not name the app: $(cat "$WORK/delete.err")"
cli nodes drain two >/dev/null
until_is "one running" replica
until_is 0 running two
removed() { cli nodes delete two --yes; }
until_is "Removed two" removed
cli nodes | grep -q two && fail "the server is still in the list"
log "OK the CLI emptied server two and removed it"
rpc WorkloadService/DeleteWorkload "{\"id\":\"$WORKLOAD\"}" >/dev/null
until_is gone listed
