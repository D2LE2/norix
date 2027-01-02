#!/usr/bin/env bash
# Disaster drill (#480): two servers with apps, a database and an incident that destroys the panel, its
# PostgreSQL and the backups on that server. Only a downloaded backup and the settings file are left. It
# follows docs/runbooks/DISASTER_RECOVERY.md and measures each step.
#
#   test/smoke/disaster-recovery.sh
#
# The second server has its own Docker, in a privileged container. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN (built when unset), RTO_SECS (120: fails when it takes longer)
set -euo pipefail

IMAGE=nginx:alpine
PG_PORT="${PG_PORT:-15436}"
CP_PORT="${CP_PORT:-18321}"
RTO_SECS="${RTO_SECS:-120}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

for tool in docker jq curl openssl psql pg_dump; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-drill-pg-$$" DIND="norix-drill-docker-$$"
CP_PID="" PROJECT="" DATABASE=""
declare -A AGENT_PID=() JOIN=() APP=() CONTAINER=()

log() { printf '[drill] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  sql "select w.name, r.status, r.last_error, n.name, n.status from workload_replicas r join workloads w on w.id=r.workload_id left join nodes n on n.id=r.assigned_node_id" >&2 || true
  for name in one two cp; do echo "--- $name log" >&2; tail -25 "$WORK/$name.log" >&2 2>/dev/null || true; done
  exit 1
}
on() { if [[ "$1" == one ]]; then docker "${@:2}"; else docker exec "$DIND" docker "${@:2}"; fi; }
db_container() { local hex="${DATABASE//-/}"; echo "norix-mdb-${hex:0:12}"; }
cleanup() {
  local pid id
  for pid in "${AGENT_PID[@]}" $CP_PID; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  for id in "${APP[@]}"; do docker ps -aq --filter "label=norix.workload_id=$id" | xargs -r docker rm -fv >/dev/null; done
  if [[ -n "$DATABASE" ]]; then
    docker rm -f "$(db_container)" >/dev/null 2>&1 || true
    docker volume rm "$(db_container)-data" >/dev/null 2>&1 || true
  fi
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

sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 240); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}
start_postgres() {
  docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=drill \
    -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
  until_is 1 sql 'select 1'
  sql "CREATE ROLE norix_app LOGIN PASSWORD 'drill'" >/dev/null
}
# The settings file that the operator keeps in another place.
SETTINGS=(DATABASE_URL="postgres://norix_app:drill@127.0.0.1:${PG_PORT}/norix?sslmode=disable"
  MIGRATION_DATABASE_URL="postgres://norix:drill@127.0.0.1:${PG_PORT}/norix?sslmode=disable"
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$(openssl rand -hex 32)" NORIX_REGISTRY=none
  NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/server/backups"
  NORIX_NODE_STALE_SECS=10)
# From an empty directory: the control plane reads the .env of the current one.
panel() { (cd "$WORK/server" && exec env "${SETTINGS[@]}" "$NORIX_CP_BIN" "$@"); }
start_panel() {
  (cd "$WORK/server" && exec env "${SETTINGS[@]}" "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1) &
  CP_PID=$!
  wait_http_ok "$NORIX_CP_URL/healthz" 60
}
start_agent() {
  local name="$1" docker_env=()
  [[ "$name" == one ]] || docker_env=("DOCKER_HOST=unix://$WORK/run/docker.sock")
  env "${docker_env[@]}" NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="${JOIN[$name]}" \
    NORIX_NODE_NAME="$name" NORIX_AGENT_WORKDIR="$WORK/agent-$name" NORIX_HEARTBEAT_SECS=1 \
    "$NORIX_AGENT_BIN" >>"$WORK/$name.log" 2>&1 &
  AGENT_PID[$name]=$!
}

mkdir "$WORK/run" "$WORK/server" "$WORK/elsewhere"
docker run -d --privileged --name "$DIND" -v "$WORK/run:/sock" docker:29-dind \
  dockerd --host=unix:///var/run/docker.sock --host=unix:///sock/docker.sock --group "$(id -g)" >/dev/null
start_postgres
docker image inspect "$IMAGE" >/dev/null 2>&1 || docker pull -q "$IMAGE" >/dev/null
docker_ready() { on two info -f ok; }
until_is ok docker_ready
docker save "$IMAGE" | docker exec -i "$DIND" docker load -q >/dev/null

start_panel
SECRETS_KEY="$(printf '%s\n' "${SETTINGS[@]}" | sed -n 's/^NORIX_BUILD_SECRETS_KEY=//p')"
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"drill\",\"adminName\":\"Drill\",\"adminEmail\":\"drill@norix.test\",\"adminPassword\":\"DisasterDrill1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
online() { sql "select count(*) from nodes where status='online' and docker_socket"; }
for name in one two; do
  JOIN[$name]="$(rpc AgentService/CreateJoinToken "{\"nodeName\":\"$name\",\"ttlSeconds\":3600}" | jq -r .token)"
  start_agent "$name"
done
until_is 2 online
cordon() { rpc AgentService/CordonNode "{\"nodeId\":\"$(sql "select id from nodes where name='$1'")\",\"cordoned\":$2}" >/dev/null; }

PROJECT="$(rpc ProjectService/CreateProject '{"name":"drill"}' | jq -r .project.id)"
# Checked inside the container: the ports of the second Docker are not on this host.
PROBE='{"readiness":{"type":"exec","command":["wget","-qO/dev/null","http://127.0.0.1"]}}'
app_json() { jq -nc --arg p "$PROJECT" --arg i "$IMAGE" --arg n "$1" --arg id "${2:-}" --arg probe "$PROBE" '{id:$id, projectId:$p, name:$n,
  imageOrSource:$i, runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:64, containerPort:80, probeSpecJson:$probe, envVars:{SECRET:"kept-value"}}'; }
create_app() { # name: created, with its variable, and deployed
  local id json
  id="$(rpc WorkloadService/CreateWorkload "{\"workload\":$(app_json "$1")}" | jq -r .workload.id)"
  APP[$1]="$id"
  json="$(app_json "$1" "$id")"
  rpc WorkloadService/UpdateWorkload "{\"workload\":$json}" >/dev/null
  rpc WorkloadService/Deploy "{\"workload\":$json,\"containerPort\":80}" >/dev/null
  until_is running app_state "$1"
}
app_state() { rpc WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" | jq -r --arg id "${APP[$1]}" '.workloads[] | select(.id == $id) | .status'; }
app_node() { sql "select n.name from workload_replicas r join nodes n on n.id=r.assigned_node_id where r.workload_id='${APP[$1]}'"; }
app_container() { on "$2" ps -q --no-trunc --filter "label=norix.workload_id=${APP[$1]}"; }

cordon two true; create_app web
DATABASE="$(rpc DatabaseService/CreateManagedDatabase "{\"projectId\":\"$PROJECT\",\"name\":\"orders\",\"engine\":\"MANAGED_DATABASE_ENGINE_POSTGRES\"}" | jq -r '.database.id')"
db_state() { sql "select status from managed_databases where id='$DATABASE'"; }
until_is ready db_state
cordon two false; cordon one true; create_app api; cordon one false
[[ "$(app_node web) $(app_node api)" == "one two" ]] || fail "each server needs an app"
[[ "$(on one exec "$(app_container web one)" printenv SECRET)" == kept-value ]] || fail "the app does not have its variable"
db_sql() { docker exec "$(db_container)" sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atqc "$0"' "$1"; }
db_sql "create table orders(n int); insert into orders values (42)" >/dev/null

# The habit of the runbook: make a backup, and keep it in another place.
BACKUP="$(curl -fsS -X POST -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/ops/backups" | jq -r '[.. | objects | select(.Status? == "completed") | .ID][0]')"
curl -fsS -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/ops/backups/$BACKUP/download" -o "$WORK/elsewhere/panel.sql"
[[ -s "$WORK/elsewhere/panel.sql" ]] || fail "the backup is empty"
sleep 2
create_app late   # after the backup: this one is the loss
# A deploy is running before the container of the version before is gone.
containers() { app_container "$1" "$2" | wc -l; }
until_is 1 containers web one; until_is 1 containers api two
CONTAINER[web]="$(app_container web one)" CONTAINER[api]="$(app_container api two)"
LATE_NODE="$(app_node late)"
log "two servers, three apps and a database; the last app is newer than the backup"

# The incident: the server of the panel is gone.
kill -9 "$CP_PID"; wait "$CP_PID" 2>/dev/null || true; CP_PID=""
docker rm -fv "$PG" >/dev/null
rm -rf "$WORK/server"
START="$(date +%s.%N)"
seconds() { echo "$(date +%s.%N) - $START" | bc | sed 's/^\./0./' | cut -c1-5; }
sleep 3
[[ "$(app_container web one) $(app_container api two)" == "${CONTAINER[web]} ${CONTAINER[api]}" ]] || fail "an app stopped with the panel"
on one exec "${CONTAINER[web]}" wget -qO/dev/null http://127.0.0.1 || fail "the app does not answer without the panel"
log "$(seconds)s  the panel is destroyed; the apps still answer"

# The runbook, from here.
mkdir "$WORK/server"
start_postgres
log "$(seconds)s  new PostgreSQL"
panel restore "$WORK/elsewhere/panel.sql" >"$WORK/restore.log" 2>&1 || fail "restore: $(tail -5 "$WORK/restore.log")"
if panel restore "$WORK/elsewhere/panel.sql" >"$WORK/again.log" 2>&1; then fail "a second restore replaced a panel with data"; fi
log "$(seconds)s  backup restored"
start_panel
log "$(seconds)s  the panel answers"
until_is 2 online
log "$(seconds)s  the two servers are connected again, with their old credentials"
until_is running app_state web
until_is running app_state api
until_is ready db_state
RTO="$(seconds)"
log "${RTO}s  apps and database as before"

# A few more heartbeats: nothing may change.
sleep 6
[[ "$(app_container web one)" == "${CONTAINER[web]}" ]] || fail "web was started again"
[[ "$(app_container api two)" == "${CONTAINER[api]}" ]] || fail "api was started again"
rpc AuthService/Login '{"email":"drill@norix.test","password":"DisasterDrill1!"}' | jq -e .token >/dev/null || fail "the password does not work"
[[ "$(db_sql 'select n from orders')" == 42 ]] || fail "the database lost its data"
[[ "$(sql "select count(*) from workloads where id='${APP[late]}'")" == 0 ]] || fail "the test needs an app newer than the backup"
[[ -n "$(app_container late "$LATE_NODE")" ]] || fail "Norix deleted a container that it does not know"
log "the app that was newer than the backup still runs on server $LATE_NODE, and the panel does not know it"

# The last step of the runbook: that container still has its port, and a new app would get the same one.
on "$LATE_NODE" rm -f "$(app_container late "$LATE_NODE")" >/dev/null
# A deployment proves that the key opens the variables.
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"${APP[web]}\"},\"containerPort\":80}" >/dev/null
# An app without volumes may move with a deployment: look for it where the panel says it is.
changed() {
  local node now
  node="$(app_node web)" now="$(app_container web "$node")"
  [[ -n "$now" && "$now" != "${CONTAINER[web]}" && "$now" != *$'\n'* ]] && on "$node" exec "$now" printenv SECRET
}
until_is kept-value changed
log "a new deployment works on server $(app_node web), and its secret variable is the same"

[[ "${RTO%.*}" -le "$RTO_SECS" ]] || fail "it took ${RTO}s, and the limit is ${RTO_SECS}s"
log "OK recovered in ${RTO}s"
