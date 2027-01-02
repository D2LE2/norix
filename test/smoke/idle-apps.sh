#!/usr/bin/env bash
# Apps that stop without visits and wake up with the next one (#359, #725), with the real panel, agent, CLI and Caddy.
#
#   test/smoke/idle-apps.sh
#   MEASURE=20 test/smoke/idle-apps.sh   # only the table of docs/user/footprint.md, with 20 apps of each kind (#362)
#
# It needs the ports 80, 443 and 2019. Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15443}" CP_PORT="${CP_PORT:-18343}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
WORK="$(mktemp -d)" PG="norix-idle-pg-$$" CADDY="norix-idle-caddy-$$" IMAGE="norix-idle-app:$$" HOST="idle.norix.test"
PROJECT="" APPS=()
declare -A PID=()
log() { printf '[idle] %s %s\n' "$(date +%T)" "$*"; }
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
fail() {
  echo "error: $*" >&2
  sql "select name, status, idle_seconds, idle, last_error from workloads" >&2 || true
  docker ps -a --filter label=norix.workload_id >&2
  for name in cp agent; do echo "--- $name log" >&2; tail -60 "$WORK/$name.log" >&2 || true; done
  exit 1
}
cleanup() {
  local pid app
  for pid in "${PID[@]}"; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  for app in "${APPS[@]}"; do docker ps -aq --filter "label=norix.workload_id=$app" | xargs -r docker rm -fv >/dev/null; done
  docker rm -fv "$PG" "$CADDY" >/dev/null 2>&1 || true
  [[ -z "$PROJECT" ]] || docker network rm "norix-p-${PROJECT//-/}" >/dev/null 2>&1 || true
  docker rmi -f "$IMAGE" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT
eventually() {
  local seconds="$1" end=$((SECONDS + $1)); shift
  until "$@" >/dev/null 2>&1; do ((SECONDS < end)) || fail "after $seconds seconds: $*"; sleep 0.5; done
}

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
rust_bin() { (cd "$ROOT/$1" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
NORIX_AGENT_BIN="${NORIX_AGENT_BIN:-$(rust_bin agent)}"
NORIX_CLI_BIN="${NORIX_CLI_BIN:-$(rust_bin cli)}"

cp "$ROOT/test/smoke/idle_app.py" "$WORK/app.py"
printf 'FROM python:3.13-alpine\nCOPY app.py /app.py\nCMD ["python3", "-u", "/app.py"]\n' >"$WORK/Dockerfile"
docker build -q -t "$IMAGE" "$WORK" >/dev/null
docker run -d --name "$CADDY" --network host caddy:2.8-alpine caddy run >/dev/null
docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
eventually 60 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null
SECRETS_KEY="$(openssl rand -hex 32)"
start_cp() {
  # From an empty directory: the control plane reads the .env of the current one.
  (mkdir -p "$WORK/cp" && cd "$WORK/cp" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    HTTP_ADDR="127.0.0.1:$CP_PORT" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_APPLY_WIREGUARD=0 "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1) &
  PID[cp]=$!
  wait_http_ok "$NORIX_CP_URL/healthz" 60
}
start_agent() {
  NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one NORIX_AGENT_WORKDIR="$WORK/agent" \
    NORIX_HEARTBEAT_SECS=2 "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
  PID[agent]=$!
}
start_cp
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"IdleAppsSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
norix() { NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
start_agent
online() { [[ "$(sql "select count(*) from nodes where name='one' and status='online' and docker_socket and idle_apps")" == 1 ]]; }
eventually 60 online
PROJECT="$(rpc ProjectService/CreateProject '{"name":"idle"}' | jq -r .project.id)"

# deploy NAME VARIABLES : the app in $APP
deploy() {
  APP="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" --arg n "$1" --arg i "$IMAGE" --argjson env "$2" '{workload:{projectId:$p, name:$n, imageOrSource:$i,
    sourceKind:"image", runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:128, containerPort:80, replicaCount:1, envVars:$env}}')" | jq -r .workload.id)"
  APPS+=("$APP")
  rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$APP\"},\"containerPort\":80}" >/dev/null
  eventually 90 page "$APP"
}
app() { rpc WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" | jq -r --arg id "$1" ".workloads[] | select(.id == \$id) | $2"; }
says() { [[ "$(app "$1" "$2")" == "$3" ]]; }
page() { [[ "$(curl -fsS -m 70 "http://127.0.0.1:$(app "$1" .hostPort)/")" == hello ]]; }
domain() { curl -fsSk -m 120 --resolve "$HOST:443:127.0.0.1" "https://$HOST${1:-/}"; }
runs() { docker ps -q --filter "label=norix.workload_id=$1" | grep -q .; }
sleeps() { says "$1" .status asleep && ! runs "$1"; }

measure() {
  local kind image app apps id port
  printf 'FROM node:24-alpine\nCMD ["node", "-e", "require(\\"http\\").createServer((_, r) => r.end(\\"hello\\\\n\\")).listen(80)"]\n' >"$WORK/Dockerfile"
  docker build -q -t "$IMAGE" "$WORK" >/dev/null
  rss() { awk '/VmRSS/ {printf "%.1f", $2 / 1024}' "/proc/${PID[agent]}/status"; }
  used() { # shellcheck disable=SC2046
    docker stats --no-stream --format '{{.MemUsage}}' $(docker ps -q --filter label=norix.workload_id) | awk '{n = $1 + 0; if ($1 ~ /GiB/) n *= 1024; sum += n} END {printf "%.0f", sum}'; }
  sleeping() { [[ "$(sql "select count(*) from workloads where idle->>'state' = 'asleep'")" == "${#APPS[@]}" ]] && [[ -z "$(docker ps -q --filter label=norix.workload_id)" ]]; }
  grep -m1 'model name' /proc/cpuinfo; nproc; free -m | awk '/Mem/ {print $2 " MiB"}'; docker version -f '{{.Server.Version}}'; date -u +%F
  printf '| Apps | On, memory of all | Asleep, memory of all | Agent before, and with all asleep | First visit, p50 / p95 | The next one, p50 |\n|---|---:|---:|---:|---:|---:|\n' >"$WORK/table"
  for kind in nginx:alpine "$IMAGE"; do
    local before; before="$(rss)"; apps=()
    for n in $(seq "$MEASURE"); do
      image="$kind"
      app="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" --arg n "${kind%%:*}-$n" --arg i "$image" '{workload:{projectId:$p, name:$n, imageOrSource:$i, sourceKind:"image",
        runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:128, containerPort:80, replicaCount:1}}')" | jq -r .workload.id)"
      APPS+=("$app") apps+=("$app")
      norix idle on --workload-id "$app" --after 2m >/dev/null
      rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$app\"},\"containerPort\":80}" >/dev/null
    done
    all_on() { [[ "$(docker ps -q --filter label=norix.workload_id | wc -l)" == "$MEASURE" ]]; }
    eventually 170 all_on
    sleep 5
    local on; on="$(used)"
    eventually 400 sleeping
    sleep 5
    local after; after="$(rss)"
    : >"$WORK/first"; : >"$WORK/next"
    for id in "${apps[@]}"; do
      port="$(app "$id" .hostPort)"
      curl -fsS -o /dev/null -w '%{time_total}\n' "http://127.0.0.1:$port/" >>"$WORK/first"
      curl -fsS -o /dev/null -w '%{time_total}\n' "http://127.0.0.1:$port/" >>"$WORK/next"
    done
    at() { sort -n "$WORK/$1" | awk -v p="$2" '{a[NR] = $1} END {i = int(NR * p + 0.999); printf "%.0f", a[i] * 1000}'; }
    [[ "$(wc -l <"$WORK/first")" == "$MEASURE" ]] || fail "a visit was lost"
    printf '| %s %s | %s MiB | 0 | %s / %s MiB | %s / %s ms | %s ms |\n' "$MEASURE" "${kind%%:*}" "$on" "$before" "$after" "$(at first 0.5)" "$(at first 0.95)" "$(at next 0.5)" >>"$WORK/table"
    eventually 400 sleeping
  done
  cat "$WORK/table"
}
if [[ -n "${MEASURE:-}" ]]; then measure; exit; fi


usage() { curl -fsS -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/apps/$hungry/usage"; }
free -m; swapon --show; cat /proc/sys/vm/swappiness
for turn in 1 2 3; do
deploy "hungry$turn" '{"EAT_MB":"112"}'; hungry="$APP"
for n in $(seq 22); do sleep 5; echo "@@ $turn $((n*5)) $(usage | jq -c .now) docker $(docker stats --no-stream --format '{{.MemUsage}}' "$(docker ps -q --filter "label=norix.workload_id=$hungry")") $(sql "select count(*), max(memory_bytes) from usage_samples where workload_id='$hungry'")"; done
c=$(docker ps -q --no-trunc --filter "label=norix.workload_id=$hungry"); cat /sys/fs/cgroup/system.slice/docker-$c.scope/memory.{current,swap.current,events}; grep -E "^(anon|file|inactive_file|inactive_anon) " /sys/fs/cgroup/system.slice/docker-$c.scope/memory.stat
done
tail -20 "$WORK/agent.log"
exit 0
log "what an app uses is what Docker says, and with more memory the warning goes (#820)"
deploy hungry '{"EAT_MB":"112"}'
hungry="$APP"
usage() { curl -fsS -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/apps/$hungry/usage"; }
now_is() { usage | jq -e --argjson mb 1048576 ".now | $1"; }
eventually 90 now_is '.memory_limit == 128 * $mb and .memory >= 0.9 * .memory_limit and .cpu >= 0 and .cpu <= 100 and .memory_node == "one"'
docker_mb="$(docker stats --no-stream --format '{{.MemUsage}}' "$(docker ps -q --filter "label=norix.workload_id=$hungry")" | awk '{printf "%d", $1}')"
now_is "(.memory / \$mb - $docker_mb) | fabs < 3" >/dev/null || fail "Docker says $docker_mb MiB, and the panel $(usage)"
[[ "$(usage | jq '.old_node')" == null && "$(usage | jq '.room.free_mb > 0')" == true ]] || fail "$(usage)"
rpc WorkloadService/UpdateWorkload "$(rpc WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" | jq -c --arg id "$hungry" '{workload: (.workloads[] | select(.id == $id) | .memoryLimitMb = "256")}')" >/dev/null
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$hungry\"},\"containerPort\":80}" >/dev/null
eventually 120 now_is '.memory_limit == 256 * $mb and .memory < 0.9 * .memory_limit'
log "ok"
