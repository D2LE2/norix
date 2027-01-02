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

# Some CI machines have a program of their own on port 443 (#830). Then all of it runs in a container of the same
# Linux, with its own Docker and its own network.
if [[ "${CI:-}" == true && -z "${NORIX_SMOKE_INSIDE:-}" ]] && ss -Hlnt | grep -qE ':(80|443) '; then
  echo "[idle] ports 80 or 443 are in use here: running in a container"
  MACHINE="norix-idle-machine-$$"
  trap 'docker rm -fv "$MACHINE" >/dev/null 2>&1 || true' EXIT
  docker run -d --privileged --name "$MACHINE" -v "$ROOT:$ROOT:ro" -v /var/lib/docker "ubuntu:$(. /etc/os-release && echo "$VERSION_ID")" sleep infinity >/dev/null
  # Docker shares out the memory between its containers only when no program stays in the first group.
  docker exec -i "$MACHINE" bash -euo pipefail <<'IN'
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -qq --no-install-recommends ca-certificates curl docker.io iproute2 jq openssl procps python3 >/dev/null
if [[ -f /sys/fs/cgroup/cgroup.controllers ]]; then
  mkdir -p /sys/fs/cgroup/init
  xargs -rn1 </sys/fs/cgroup/cgroup.procs >/sys/fs/cgroup/init/cgroup.procs 2>/dev/null || true
  sed 's/ / +/g; s/^/+/' /sys/fs/cgroup/cgroup.controllers >/sys/fs/cgroup/cgroup.subtree_control
fi
dockerd >/var/log/dockerd.log 2>&1 &
for _ in $(seq 60); do docker info >/dev/null 2>&1 && exit; sleep 1; done
tail -20 /var/log/dockerd.log; exit 1
IN
  docker exec -e CI=true -e NORIX_SMOKE_INSIDE=1 -e NORIX_CP_BIN -e NORIX_AGENT_BIN -e NORIX_CLI_BIN "$MACHINE" bash "$ROOT/test/smoke/idle-apps.sh"
  exit
fi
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
  sql "select hostname, status, last_error from domain_routes" >&2 || true
  docker logs "$CADDY" 2>&1 | tail -40 >&2 || true
  curl -skv -m 5 --resolve "$HOST:443:127.0.0.1" "https://$HOST/" 2>&1 | tail -15 >&2 || true
  ss -ltnp 2>/dev/null | grep -E ':(80|443|2019) ' >&2 || true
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

log "off by default"
deploy web '{"SLOW":"1"}'
web="$APP"
rpc WorkloadService/AssignDomain "{\"workloadId\":\"$web\",\"hostname\":\"$HOST\",\"tlsMode\":\"internal\"}" >/dev/null
eventually 60 domain
says "$web" '.idle.seconds // 0' 0 || fail "the option is on"

log "on: the domain works all the time while the container is replaced"
(while [[ ! -e "$WORK/stop" ]]; do domain >/dev/null || echo lost >>"$WORK/lost"; sleep 0.1; done) &
PID[visits]=$!
norix idle on --workload-id "$web" --after 1m
eventually 60 says "$web" .idle.state awake
sleep 5
touch "$WORK/stop"; wait "${PID[visits]}"; unset 'PID[visits]'
[[ ! -e "$WORK/lost" ]] || fail "$(wc -l <"$WORK/lost") visits were lost"

log "a WebSocket and a download last more than the time without visits"
python3 "$ROOT/test/smoke/idle_app.py" "$HOST" 443 80 >"$WORK/ws" 2>&1 &
ws=$!
[[ "$(domain /slow/80 | tail -1)" == hello ]] || fail "the download was cut"
wait "$ws" && [[ "$(cat "$WORK/ws")" == ok ]] || fail "the WebSocket was cut: $(cat "$WORK/ws")"

log "it sleeps without visits, and it is not a problem"
eventually 240 sleeps "$web"
[[ "$(curl -fsS -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/home" | jq '.attention | length')" == 0 ]] || fail "asleep needs attention"

log "100 visits at once by the domain: all get their page, and the app starts once"
seq 100 | xargs -P 100 -I{} curl -fsSk -m 70 --resolve "$HOST:443:127.0.0.1" -o "$WORK/visit-{}" "https://$HOST/" || fail "a visit was lost"
[[ "$(cat "$WORK"/visit-* | grep -c hello)" == 100 ]] || fail "$(cat "$WORK"/visit-* | grep -c hello) of 100"
eventually 20 says "$web" .idle.wakesToday 1
log "the first visit waited $(app "$web" .idle.lastWakeMs) ms; the app takes 1000 to start"

log "the panel is off: it sleeps, the agent starts again, and a visit wakes it"
docker restart "$CADDY" >/dev/null # It closes the connections that it keeps for later.
port="$(app "$web" .hostPort)"
kill -9 "${PID[cp]}"; wait "${PID[cp]}" 2>/dev/null || true
gone() { ! runs "$web"; }
eventually 100 gone
kill -9 "${PID[agent]}"; wait "${PID[agent]}" 2>/dev/null || true
start_agent
sleep 3
runs "$web" && fail "the agent woke it"
[[ "$(curl -fsS -m 70 --retry 5 --retry-connrefused "http://127.0.0.1:$port/")" == hello ]] || fail "it does not wake up without the panel"
start_cp
eventually 60 says "$web" .idle.state awake

log "stopped by a person: a visit does not start it"
rpc WorkloadService/StopWorkload "{\"workloadId\":\"$web\"}" >/dev/null
eventually 60 says "$web" .status stopped
eventually 60 gone # The agent was waiting for the panel.
curl -sS -m 5 "http://127.0.0.1:$port/" >/dev/null 2>&1 && fail "somebody answers"
sleep 3
runs "$web" && fail "a visit started it"
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$web\"},\"containerPort\":80}" >/dev/null
eventually 60 page "$web"

log "an app that does not wake up: the visitor gets a clear answer, and the owner the reason"
deploy once '{"ONLY_ONCE":"1"}'
once="$APP"
norix idle on --workload-id "$once" --after 1m
eventually 60 says "$once" .idle.state awake
eventually 60 page "$once"
eventually 120 sleeps "$once"
curl -sS -i -m 70 "http://127.0.0.1:$(app "$once" .hostPort)/" >"$WORK/answer"
grep -q '^HTTP/1.1 503 ' "$WORK/answer" && grep -qi '^retry-after: 60' "$WORK/answer" || fail "$(cat "$WORK/answer")"
eventually 20 says "$once" .status failed
app "$once" .lastError | grep -q "ended with the code 1" || fail "the reason: $(app "$once" .lastError)"
runs "$once" && fail "it is still trying"

log "the button of the panel wakes it, and off leaves it on"
eventually 240 sleeps "$web"
norix idle wake --workload-id "$web"
eventually 30 says "$web" .idle.state awake
norix idle off --workload-id "$web"
eventually 60 says "$web" '.idle.state // "none"' none
eventually 30 page "$web"
sleep 70
runs "$web" || fail "it stopped with the option off"

log "what an app uses is what Docker says, and a new limit arrives (#820)"
deploy hungry '{"EAT_MB":"64"}'
hungry="$APP"
usage() { curl -fsS -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/apps/$hungry/usage"; }
now_is() { usage | jq -e --argjson mb 1048576 ".now | $1"; }
# Far from its limit: near it, Linux moves some to the swap, and the number changes all the time.
eventually 90 now_is '.memory_limit == 128 * $mb and .memory > 64 * $mb and .cpu >= 0 and .cpu <= 100 and .memory_node == "one"'
docker_mb="$(docker stats --no-stream --format '{{.MemUsage}}' "$(docker ps -q --filter "label=norix.workload_id=$hungry")" | awk '{printf "%d", $1}')"
now_is "(.memory / \$mb - $docker_mb) | fabs < 3" >/dev/null || fail "Docker says $docker_mb MiB, and the panel $(usage)"
[[ "$(usage | jq '.old_node')" == null && "$(usage | jq '.room.free_mb > 0')" == true ]] || fail "$(usage)"
rpc WorkloadService/UpdateWorkload "$(rpc WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" | jq -c --arg id "$hungry" '{workload: (.workloads[] | select(.id == $id) | .memoryLimitMb = "256")}')" >/dev/null
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$hungry\"},\"containerPort\":80}" >/dev/null
eventually 120 now_is '.memory_limit == 256 * $mb'
log "ok"
