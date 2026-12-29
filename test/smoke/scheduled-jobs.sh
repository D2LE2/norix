#!/usr/bin/env bash
# Scheduled jobs with two real control planes, a real agent and the CLI (#482). The leader is killed at the
# moment of a run: each time runs once.
#
#   test/smoke/scheduled-jobs.sh
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15438}" CP_PORT="${CP_PORT:-18324}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

WORK="$(mktemp -d)"
PG="norix-jobs-pg-$$"
PROJECT="" APP=""
declare -A PID=()

log() { printf '[jobs] %s\n' "$*"; }
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
fail() {
  echo "error: $*" >&2
  sql "select j.name, r.scheduled_at, r.status, r.reason, r.attempt, r.error from job_runs r join scheduled_jobs j on j.id = r.job_id order by r.created_at" >&2 || true
  for name in cp1 cp2 agent; do echo "--- $name log" >&2; tail -20 "$WORK/$name.log" >&2 2>/dev/null || true; done
  exit 1
}
cleanup() {
  local pid
  for pid in "${PID[@]}"; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  for run in $(sql 'select id from job_runs' 2>/dev/null); do docker ps -aq --filter "label=norix.job_run_id=$run" | xargs -r docker rm -f >/dev/null; done
  [[ -z "$APP" ]] || docker ps -aq --filter "label=norix.workload_id=$APP" | xargs -r docker rm -fv >/dev/null
  [[ -z "$PROJECT" ]] || docker network rm "norix-p-${PROJECT//-/}" >/dev/null 2>&1 || true
  docker rm -fv "$PG" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
rust_bin() { (cd "$ROOT/$1" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
NORIX_AGENT_BIN="${NORIX_AGENT_BIN:-$(rust_bin agent)}"
NORIX_CLI_BIN="${NORIX_CLI_BIN:-$(rust_bin cli)}"

until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 140); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null

SECRETS_KEY="$(openssl rand -hex 32)"
start_cp() {
  local name="$1" port="$2"
  mkdir -p "$WORK/$name"
  # From an empty directory: the control plane reads the .env of the current one.
  (cd "$WORK/$name" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    HTTP_ADDR="127.0.0.1:$port" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_APPLY_WIREGUARD=0 \
    NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 "$NORIX_CP_BIN" >"$WORK/$name.log" 2>&1) &
  PID[$name]=$!
  wait_http_ok "http://127.0.0.1:$port/healthz" 60
}
start_agent() {
  NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one \
    NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
  PID[agent]=$!
}
# cp1 has the lease, and the people and the agent use cp2.
start_cp cp1 "$((CP_PORT + 1))"
start_cp cp2 "$CP_PORT"
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"ScheduledJobs1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
norix() { NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
start_agent
# An agent that is killed at once has no time to write that a job started, so ask Docker.
docker events --filter event=start --filter label=norix.job_run_id --format '{{.Actor.ID}}' >"$WORK/starts" &
PID[events]=$!
until_is online sql "select status from nodes where name='one' and docker_socket"

PROJECT="$(rpc ProjectService/CreateProject '{"name":"jobs"}' | jq -r .project.id)"
# job NAME COMMAND JSON : creates a job of an image, once a year unless the JSON says something else
job() {
  local json
  json="$(jq -nc --arg p "$PROJECT" --arg n "$1" --arg c "$2" --argjson more "${3:-"{}"}" \
    '{job: ({projectId:$p, name:$n, image:"alpine:3.20", command:$c, schedule:"0 0 1 1 *"} + $more), variables:{GREETING:"hola"}}')"
  rpc JobService/CreateJob "$json" | jq -r .job.id
}
last() { sql "select $2 from job_runs where job_id='$1' order by created_at desc limit 1"; }
containers() { docker ps -aq --filter "label=norix.job_run_id=$1" | wc -l; }

log "every minute, and the leader dies at the time of a run"
minute="$(job minute 'echo "$GREETING $(date +%M)"' '{"schedule":"* * * * *"}')"
until_is 1 sql "select count(*) from job_runs where job_id='$minute' and status='succeeded'"
sleep "$((60 - $(date +%-S)))"
kill -9 "${PID[cp1]}"

log "the variables, the log and the exit code"
hello="$(job hello 'echo "$GREETING, one"; echo two; exit 3' '{"maxRetries":1}')"
run="$(norix cron run "$hello" | cut -f1)"
until_is "failed exit 3 2" last "$hello" "status || ' ' || reason || ' ' || exit_code || ' ' || attempt"
[[ "$(norix cron logs "$run")" == $'hola, one\ntwo\n--- 1: it ended with code 3 ---\nhola, one\ntwo' ]] || fail "log: $(norix cron logs "$run")"
until_is 0 containers "$run"

log "the maximum time, and one at a time"
slow="$(job slow 'sleep 600' '{"timeoutSeconds":4}')"
run="$(norix cron run "$slow" | cut -f1)"
until_is running last "$slow" status
norix cron run "$slow" >"$WORK/out" 2>&1 && fail "the same job started twice"
grep -q "already running" "$WORK/out" || fail "$(cat "$WORK/out")"
until_is "failed timeout" last "$slow" "status || ' ' || reason"
until_is 0 containers "$run"

log "an agent that starts again continues with the run"
long="$(job long 'echo start; sleep 6; echo end')"
run="$(norix cron run "$long" | cut -f1)"
until_is 1 containers "$run"
kill -9 "${PID[agent]}"
start_agent
until_is succeeded last "$long" status
[[ "$(norix cron logs "$run")" == $'start\nend' ]] || fail "log: $(norix cron logs "$run")"

log "a job of an app has its image, its variables and its network; a deleted job stops"
APP="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" '{workload:{projectId:$p, name:"web", imageOrSource:"nginx:alpine", sourceKind:"image",
  runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:64, containerPort:80, replicaCount:1, envVars:{FROM_APP:"yes", GREETING:"app"}}}')" | jq -r .workload.id)"
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$APP\"},\"containerPort\":80}" >/dev/null
until_is running sql "select status from workloads where id='$APP'"
web="$(docker ps --filter "label=norix.workload_id=$APP" --format '{{.Names}}')"
of_app="$(job of-app 'nginx -v 2>&1 | cut -c1-14; echo "$FROM_APP $GREETING"; wget -qO- http://'"$web"' | grep -o "Welcome to nginx" | head -1; sleep 600' "{\"image\":\"\",\"workloadId\":\"$APP\"}")"
run="$(norix cron run "$of_app" | cut -f1)"
of_app_log() { norix cron logs "$run" | tail -2 | tr '\n' '.'; }
until_is "yes hola.Welcome to nginx." of_app_log
rpc JobService/DeleteJob "{\"id\":\"$of_app\"}" >/dev/null
until_is 0 containers "$run"

log "another control plane has the lease, and no time ran twice"
until_is t sql "select count(*) >= 3 from job_runs where job_id='$minute' and status='succeeded'"
times="$(sql "select count(*), count(distinct date_trunc('minute', scheduled_at)) from job_runs where job_id='$minute'")"
[[ "${times%|*}" == "${times#*|}" ]] || fail "runs and times: $times"
rpc JobService/UpdateJob "$(rpc JobService/GetJob "{\"id\":\"$minute\"}" | jq -c '{job: (.job + {paused: true} | del(.lastRun))}')" >/dev/null
until_is 0 sql "select count(*) from job_runs where status in ('pending', 'running')"
for run in $(sql "select id from job_runs where job_id='$minute'"); do
  [[ "$(norix cron logs "$run" | grep -c hola)" == 1 ]] || fail "the run $run wrote: $(norix cron logs "$run")"
done
norix cron ls | grep -P "minute\t.*\tpaused\tlast: succeeded" >/dev/null || fail "$(norix cron ls)"
# Every container that the agent started belongs to one attempt. The deleted job had one.
attempts="$(sql "select sum(attempt) + 1 from job_runs")"
starts="$(wc -l <"$WORK/starts")"
[[ "$attempts" == "$starts" ]] || fail "$attempts attempts and $starts containers"
log "ok"
