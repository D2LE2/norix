#!/usr/bin/env bash
# Restart/adopt smoke (#315): restarts the agent and the control plane in random order and
# checks that the workload container is never replaced.
#
#   test/smoke/restart-adopt.sh              # 20 restarts
#   N=50 SEED=7 test/smoke/restart-adopt.sh
#
# Runs both processes on this host, with a disposable Postgres and its own ports. It only
# removes the containers and the volume it created.
#
# Env: N, SEED, IMAGE, NORIX_CP_BIN, NORIX_AGENT_BIN (built when unset), NORIX_SMOKE_KEEP_LOGS=1
set -euo pipefail

N="${N:-20}"
SEED="${SEED:-$$}"
IMAGE="${IMAGE:-nginx:alpine}"
CONTAINER_PORT="${CONTAINER_PORT:-80}"
PG_PORT="${PG_PORT:-55432}"
CP_PORT="${CP_PORT:-18315}"
# On a busy machine heartbeats can be 10 s apart: a lower limit marks a healthy node as offline.
STALE_SECS="${STALE_SECS:-20}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

for tool in docker jq curl openssl; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-315-$$"
CP_PID="" AGENT_PID="" REPLICA="" VOLUME=""

log() { printf '[restart-adopt] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  echo "--- agent log" >&2; tail -30 "$WORK/agent.log" >&2 || true
  echo "--- control plane log" >&2; tail -15 "$WORK/cp.log" >&2 || true
  exit 1
}
stop_pid() {
  [[ -n "$1" ]] || return 0
  kill -9 "$1" 2>/dev/null || true   # -9: a crash, not a clean shutdown
  wait "$1" 2>/dev/null || true
}
cleanup() {
  stop_pid "$AGENT_PID"; stop_pid "$CP_PID"
  if [[ -n "$REPLICA" ]]; then
    docker ps -aq --filter "label=norix.replica_id=$REPLICA" | xargs -r docker rm -f >/dev/null
  fi
  [[ -z "$VOLUME" ]] || docker volume rm "$VOLUME" >/dev/null 2>&1 || true
  docker rm -f "$PG" >/dev/null 2>&1 || true
  if [[ "${NORIX_SMOKE_KEEP_LOGS:-0}" == 1 ]]; then log "logs: $WORK"; else rm -rf "$WORK"; fi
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

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
for _ in $(seq 60); do sql 'select 1' >/dev/null 2>&1 && break; sleep 0.5; done
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null

SECRETS_KEY="$(openssl rand -hex 32)"
start_cp() {
  env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none \
    NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
    NORIX_SANDBOX_WARM_POOL_SIZE=0 NORIX_NODE_STALE_SECS="$STALE_SECS" NORIX_DELETE_ORPHAN_AFTER=3s NORIX_ALLOW_INSECURE_BOOTSTRAP=1 "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1 &
  CP_PID=$!
}
start_agent() {
  env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=smoke \
    NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 \
    "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
  AGENT_PID=$!
}

start_cp
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"RestartSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
JOIN="$(norix_rpc_ok v1.AgentService/CreateJoinToken '{"nodeName":"smoke","ttlSeconds":3600}' "$TOKEN" | jq -r .token)"
start_agent
for _ in $(seq 60); do
  [[ "$(sql "select count(*) from nodes where name='smoke' and status='online' and docker_socket")" == 1 ]] && break
  sleep 0.5
done

PROJECT="$(norix_rpc_ok v1.ProjectService/CreateProject '{"name":"smoke"}' "$TOKEN" | jq -r .project.id)"
WORKLOAD_JSON="$(jq -nc --arg p "$PROJECT" --arg i "$IMAGE" --argjson port "$CONTAINER_PORT" '{
  projectId:$p, name:"adopt", imageOrSource:$i, runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:256, containerPort:$port,
  envVars:{POSTGRES_PASSWORD:"smoke"}, volumeMounts:[{name:"data",mountPath:"/smoke"}]}')"
WORKLOAD="$(norix_rpc_ok v1.WorkloadService/CreateWorkload "{\"workload\":$WORKLOAD_JSON}" "$TOKEN" | jq -r .workload.id)"
VOLUME="norix-wv-$(tr -d - <<<"$WORKLOAD" | cut -c1-12)-data"
deploy() {
  norix_rpc_ok v1.WorkloadService/Deploy \
    "$(jq -nc --argjson w "$WORKLOAD_JSON" --arg id "$WORKLOAD" --argjson port "$CONTAINER_PORT" \
      '{workload:($w+{id:$id}),containerPort:$port}')" "$TOKEN" >/dev/null
}
deploy
REPLICA="$(sql "select id from workload_replicas where workload_id='$WORKLOAD'")"

row() { sql "select status||' '||desired_action||' '||container_id from workload_replicas where id='$REPLICA'"; }
generation() { sql "select desired_generation from workload_replicas where id='$REPLICA'"; }
wait_row() { # expected "status action container"
  for _ in $(seq 120); do [[ "$(row)" == "$1" ]] && return 0; sleep 0.25; done
  fail "replica is '$(row)', expected '$1' ($2)"
}
container() { docker ps -a --no-trunc -q --filter "label=norix.replica_id=$REPLICA"; }

for _ in $(seq 240); do [[ "$(row)" == "running none "* ]] && break; sleep 0.5; done
ID="$(container)"
wait_row "running none $ID" "first deploy"
GEN="$(generation)"
docker exec "$ID" sh -c 'echo layer >/writable-layer && echo volume >/smoke/data'
SINCE="$(date +%s)"
log "container ${ID:0:12} generation $GEN; $N restarts, seed $SEED"

heartbeats() { sql "select inventory_boot_id||':'||inventory_sequence from nodes where name='smoke'"; }
RANDOM=$SEED
agents=0 cps=0 boths=0
for i in $(seq "$N"); do
  before="$(heartbeats)"
  case $((RANDOM % 3)) in
    0) what=agent; agents=$((agents + 1)); stop_pid "$AGENT_PID"; start_agent ;;
    1) what=control-plane; cps=$((cps + 1)); stop_pid "$CP_PID"; start_cp ;;
    2) what=both; boths=$((boths + 1))
       stop_pid "$CP_PID"; stop_pid "$AGENT_PID"; start_agent; sleep 1; start_cp ;;
  esac
  # A new inventory means the agent finished a full scan → report cycle after the restart.
  for _ in $(seq 160); do [[ "$(heartbeats)" != "$before" ]] && break; sleep 0.25; done
  [[ "$(heartbeats)" != "$before" ]] || fail "#$i $what: agent did not report again"
  [[ "$(container)" == "$ID" ]] || fail "#$i $what: container changed: $(container)"
  [[ "$(generation)" == "$GEN" ]] || fail "#$i $what: generation $GEN -> $(generation)"
  wait_row "running none $ID" "#$i $what"
done

# One more full cycle, so the last restart also had time to do damage.
sleep 3
created="$(docker events --since "$SINCE" --until "$(date +%s)" --filter event=create \
  --filter "label=norix.replica_id=$REPLICA" --format '{{.Actor.ID}}' | wc -l)"
[[ "$created" == 0 ]] || fail "$created spurious container(s) created"
log "OK $N restarts (agent=$agents control-plane=$cps both=$boths): spurious runs=0, same container, generation $GEN"

docker stop "$ID" >/dev/null
for _ in $(seq 80); do [[ "$(docker inspect -f '{{.State.Running}}' "$ID")" == true ]] && break; sleep 0.25; done
[[ "$(docker inspect -f '{{.State.Running}}' "$ID")" == true ]] || fail "manual docker stop was not healed"
log "OK docker stop by hand: started again, same container"

norix_rpc_ok v1.WorkloadService/StopWorkload "{\"workloadId\":\"$WORKLOAD\"}" "$TOKEN" >/dev/null
wait_row "stopped none $ID" "stop"
[[ "$(docker inspect -f '{{.State.Running}}' "$ID")" == false ]] || fail "stop left it running"
deploy
wait_row "running none $ID" "start after stop"
[[ "$(docker exec "$ID" cat /writable-layer /smoke/data | xargs)" == "layer volume" ]] || fail "data lost"
log "OK Stop + Start: same container, writable layer and volume intact"

deploy
for _ in $(seq 160); do
  new="$(row)"; [[ "$new" == "running none "* && "$new" != *"$ID" ]] && break; sleep 0.25
done
[[ "$(row)" == "running none "* && "$(container)" != "$ID" && "$(container | wc -l)" == 1 ]] \
  || fail "Restart must replace the container: $(row) / $(container)"
[[ "$(docker exec "$(container)" cat /smoke/data)" == volume ]] || fail "volume lost"
log "OK explicit Restart: container replaced once, volume intact"

# Delete with the node down (#293): nothing may claim that the container is gone.
listed_status() {
  norix_rpc_ok v1.WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" "$TOKEN" \
    | jq -r --arg id "$WORKLOAD" '.workloads[]? | select(.id == $id) | .status'
}
stop_pid "$AGENT_PID"; AGENT_PID=""
norix_rpc_ok v1.WorkloadService/DeleteWorkload "{\"id\":\"$WORKLOAD\"}" "$TOKEN" >/dev/null
[[ "$(listed_status)" == deleting ]] || fail "expected deleting, got '$(listed_status)'"
for _ in $(seq 120); do [[ "$(listed_status)" == orphaned ]] && break; sleep 0.5; done
[[ "$(listed_status)" == orphaned ]] || fail "expected orphaned, got '$(listed_status)'"
[[ -n "$(container)" ]] || fail "the container disappeared without an agent"
log "OK Delete with the node down: shown as orphaned, container still there"

start_agent
for _ in $(seq 80); do
  [[ -z "$(container)" && "$(sql "select count(*) from workloads where id='$WORKLOAD'")" == 0 ]] && break
  sleep 0.25
done
[[ -z "$(container)" ]] || fail "delete left the container"
[[ "$(sql "select count(*) from workloads where id='$WORKLOAD'")" == 0 ]] || fail "delete did not purge the row"
docker volume inspect "$VOLUME" >/dev/null || fail "delete removed the volume"
log "OK Delete: container gone, row purged, volume kept"
