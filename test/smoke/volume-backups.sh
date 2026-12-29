#!/usr/bin/env bash
# Backups of the volumes of the apps, with the real panel, agent, CLI and a server compatible with S3 (#484).
# The first server is lost with its volume, and another server gets the data from S3.
#
#   test/smoke/volume-backups.sh
#
# The second server has its own Docker, in a privileged container. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

IMAGE=nginx:alpine
PG_PORT="${PG_PORT:-55437}" CP_PORT="${CP_PORT:-18322}" S3_PORT="${S3_PORT:-18323}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

WORK="$(mktemp -d)"
PG="norix-volumes-pg-$$" DIND="norix-volumes-docker-$$" S3="norix-volumes-s3-$$"
CP_PID="" PROJECT=""
declare -A AGENT_PID=() APP=()

log() { printf '[volumes] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  sql "select kind, volume, status, remote, scheduled, error from volume_operations order by created_at" >&2 || true
  for name in one two cp; do echo "--- $name log" >&2; tail -20 "$WORK/$name.log" >&2 2>/dev/null || true; done
  exit 1
}
on() { if [[ "$1" == one ]]; then docker "${@:2}"; else docker exec "$DIND" docker "${@:2}"; fi; }
volume_of() { local hex="${APP[$1]//-/}"; echo "norix-wv-${hex:0:12}-data"; }
cleanup() {
  local pid id
  for pid in "${AGENT_PID[@]}" $CP_PID; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  for id in "${APP[@]}"; do docker ps -aq --filter "label=norix.workload_id=$id" | xargs -r docker rm -fv >/dev/null; done
  [[ -z "${APP[old]:-}" ]] || docker volume rm "$(volume_of old)" "$(volume_of old | sed 's/data$/before/')" >/dev/null 2>&1 || true
  [[ -z "$PROJECT" ]] || docker network rm "norix-p-${PROJECT//-/}" >/dev/null 2>&1 || true
  docker rm -fv "$PG" "$DIND" "$S3" >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
rust_bin() { (cd "$ROOT/$1" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
NORIX_AGENT_BIN="${NORIX_AGENT_BIN:-$(rust_bin agent)}"
NORIX_CLI_BIN="${NORIX_CLI_BIN:-$(rust_bin cli)}"

sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 180); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}

mkdir "$WORK/run" "$WORK/server"
docker run -d --privileged --name "$DIND" -v "$WORK/run:/sock" docker:29-dind \
  dockerd --host=unix:///var/run/docker.sock --host=unix:///sock/docker.sock --group "$(id -g)" >/dev/null
# It checks the signature of every request, and keeps the objects as files.
docker run -d --name "$S3" -p "127.0.0.1:${S3_PORT}:7070" -e ROOT_ACCESS_KEY=smoke -e ROOT_SECRET_KEY=smoke-secret \
  versity/versitygw:v1.12.0 posix /tmp >/dev/null
docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null
docker exec "$S3" mkdir /tmp/norix /tmp/panel
for image in "$IMAGE" alpine:3.20; do docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image" >/dev/null; done
docker_ready() { on two info -f ok; }
until_is ok docker_ready
docker save "$IMAGE" alpine:3.20 | docker exec -i "$DIND" docker load -q >/dev/null

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
(cd "$WORK/server" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_APPLY_WIREGUARD=0 \
  NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_NODE_STALE_SECS=10 \
  NORIX_BACKUP_S3_BUCKET=norix NORIX_BACKUP_S3_ENDPOINT="http://127.0.0.1:${S3_PORT}" \
  NORIX_BACKUP_S3_ACCESS_KEY_ID=smoke NORIX_BACKUP_S3_SECRET_ACCESS_KEY=smoke-secret \
  "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"VolumeSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
norix() { NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
start_agent() {
  local name="$1" docker_env=() join
  [[ "$name" == one ]] || docker_env=("DOCKER_HOST=unix://$WORK/run/docker.sock")
  join="$(rpc AgentService/CreateJoinToken "{\"nodeName\":\"$name\",\"ttlSeconds\":3600}" | jq -r .token)"
  env "${docker_env[@]}" NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$join" \
    NORIX_NODE_NAME="$name" NORIX_AGENT_WORKDIR="$WORK/agent-$name" NORIX_HEARTBEAT_SECS=1 \
    "$NORIX_AGENT_BIN" >>"$WORK/$name.log" 2>&1 &
  AGENT_PID[$name]=$!
  until_is online sql "select status from nodes where name='$name' and docker_socket"
}
app_state() { rpc WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" | jq -r --arg id "${APP[$1]}" '.workloads[] | select(.id == $id) | .status'; }
settled() { sql "select status from workload_replicas where workload_id='${APP[$1]}' and desired_action='none'"; }
container() { on "$2" ps -q --filter "label=norix.workload_id=${APP[$1]}"; }
create_app() {
  local json
  json="$(jq -nc --arg p "$PROJECT" --arg n "$1" --arg i "$IMAGE" '{projectId:$p, name:$n, imageOrSource:$i, runtime:"RUNTIME_TYPE_CONTAINER",
    memoryLimitMb:64, containerPort:80, volumeMounts:[{name:"data", mountPath:"/data"}],
    probeSpecJson:"{\"readiness\":{\"type\":\"exec\",\"command\":[\"wget\",\"-qO/dev/null\",\"http://127.0.0.1\"]}}"}')"
  APP[$1]="$(rpc WorkloadService/CreateWorkload "{\"workload\":$json}" | jq -r .workload.id)"
  rpc WorkloadService/UpdateWorkload "{\"workload\":$(jq -c --arg id "${APP[$1]}" '.id=$id' <<<"$json")}" >/dev/null
  deploy "$1"
}
deploy() { rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"${APP[$1]}\"},\"containerPort\":80}" >/dev/null; until_is running app_state "$1"; }
stop() { norix stop --workload-id "${APP[$1]}" >/dev/null; until_is stopped settled "$1"; }
operation() { sql "select status from volume_operations where id='$1'"; }
# The files with their owner, permissions and content. Of a link, only where it goes: tar of BusyBox
# does not keep its owner.
snapshot() { on "$2" run --rm -v "$(volume_of "$1"):/v:ro" alpine:3.20 sh -c 'cd /v; find . ! -type l -exec stat -c "%n %u:%g %a" {} + | sort; find . -type l -exec readlink {} +; find . -type f -exec sha256sum {} + | sort'; }

start_agent one
PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
create_app old
# 40 MB that cannot be compressed: three parts.
docker exec "$(container old one)" sh -c 'cd /data; head -c 40000000 /dev/urandom > big; mkdir -p dir; echo hello > dir/file; ln -s dir/file link; chmod 700 dir; chown -R 101:101 .'
snapshot old one >"$WORK/before"

BACKUP="$(norix volume backup --workload-id "${APP[old]}" --volume data | cut -f1)"
until_is 'done' operation "$BACKUP"
[[ "$(docker exec "$S3" find /tmp/norix -name '*.tar.gz' | wc -l)" == 1 ]] || fail "objects in S3"
[[ -z "$(find "$WORK/agent-one" -name '*.tar.gz' -o -name '*.partial')" ]] || fail "a copy stays on the server"
norix volume ls --workload-id "${APP[old]}" | grep -q $'\tdone\t.*\tS3\t' || fail "$(norix volume ls --workload-id "${APP[old]}")"
if grep -rqE 'X-Amz-Signature|smoke-secret' "$WORK"/*.log; then fail "a log has a key of S3"; fi
log "backup in S3, and nothing on the server"

if norix volume restore --workload-id "${APP[old]}" --volume data --backup "$BACKUP" --yes 2>"$WORK/refused"; then fail "it replaced the data of a running app"; fi
grep -q "stop the app first" "$WORK/refused" || fail "$(cat "$WORK/refused")"
stop old
docker run --rm -v "$(volume_of old):/v" alpine:3.20 sh -c 'cd /v; rm big; echo later > new'
snapshot old one >"$WORK/changed"

object="$(docker exec "$S3" find /tmp/norix -name '*.tar.gz')"
# Several bytes: one alone is sometimes the same that was there.
docker exec "$S3" sh -c "cp -p $object /tmp/good && printf damaged-by-the-test | dd of=$object bs=1 seek=1000 conv=notrunc 2>/dev/null"
restore() { norix volume restore --workload-id "${APP[$1]}" --volume data --backup "$BACKUP" --yes | cut -f1; }
until_is failed operation "$(restore old)"
diff "$WORK/changed" <(snapshot old one) || fail "a damaged backup changed the volume"
log "a damaged backup is refused, and the volume does not change"
docker exec "$S3" sh -c "cat /tmp/good > $object"
until_is 'done' operation "$(restore old)"
diff "$WORK/before" <(snapshot old one) || fail "the data is not the same"
deploy old
log "restored in its place"

# From now on the destination is the one of the panel. The backup of before is still in the first bucket.
address="http://$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$S3"):7070"
destination() { curl -sS -w '%{http_code}' -X "$1" "$NORIX_CP_URL/api/ops/destination${2:-}" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d "${3:-}"; }
place() { jq -nc --arg e "$address" --arg s "$1" '{service:"other", endpoint:$e, bucket:"panel", access_key_id:"smoke", secret_key:$s}'; }
[[ "$(destination GET)" == *'"source":"settings"'*200 ]] || fail "$(destination GET)"
[[ "$(destination PUT "" "$(place wrong)")" == *"secret key is not right"*400 ]] || fail "a wrong key: $(destination PUT "" "$(place wrong)")"
saved="$(destination PUT "" "$(place smoke-secret)")"
[[ "$saved" == *'"source":"panel"'*200 && "$saved" != *smoke-secret* ]] || fail "$saved"
[[ "$(destination POST /check)" == *200 ]] || fail "$(destination POST /check)"
[[ -z "$(docker exec "$S3" find /tmp/panel -type f)" ]] || fail "the file of the check stays"

# The app runs. Norix stops it, saves what it has now, and starts it at the end.
docker exec "$(container old one)" sh -c 'echo later > /data/new'
snapshot old one >"$WORK/changed"
again="$(norix volume restore --workload-id "${APP[old]}" --volume data --backup "$BACKUP" --stop-app --yes | cut -f1)"
until_is 'done' operation "$again"
until_is running app_state old
diff "$WORK/before" <(snapshot old one) || fail "the data is not the same after --stop-app"
[[ "$(docker exec "$S3" find /tmp/panel -name '*.tar.gz' | wc -l)" == 1 ]] || fail "what the volume had was not saved in the new place"
SAFETY="$(sql "select safety_id from volume_operations where id='$again'")"
norix volume restore --workload-id "${APP[old]}" --volume before --backup "$SAFETY" --new >/dev/null
until_is 'done' sql "select status from volume_operations where volume='before'"
[[ "$(docker run --rm -v "$(volume_of old | sed 's/data$/before/'):/v" alpine:3.20 cat /v/new)" == later ]] || fail "the saved data is not the one of before"
log "the panel has the destination, and a running app is restored in its place"

# Only the last automatic one stays, and the one made by hand too.
norix volume schedule --workload-id "${APP[old]}" --volume data --cron '0 3 * * *' --keep 1 | grep -q 'keeps 1' || fail "schedule"
automatic() { sql "select count(*) from volume_operations where scheduled and status='done'"; }
finished() { sql "select count(*) from volume_operations where scheduled and finished_at is not null or status='deleting'"; }
objects() { docker exec "$S3" find /tmp/norix /tmp/panel -name '*.tar.gz' | wc -l; }
for turn in 1 2; do
  previous="$(sql "select coalesce(max(created_at)::text, '') from volume_operations where scheduled")"
  sql "update volume_backup_plans set next_at = now()" >/dev/null
  newer() { sql "select status from volume_operations where scheduled and created_at::text > '$previous'"; }
  until_is 'done' newer
done
until_is 1 automatic
until_is 3 objects
log "automatic backups: turn $turn, and only the last one stays"

# The first server is lost, with its volume.
kill -9 "${AGENT_PID[one]}"; wait "${AGENT_PID[one]}" 2>/dev/null || true
docker rm -f "$(container old one)" >/dev/null
docker volume rm "$(volume_of old)" >/dev/null
until_is offline sql "select status from nodes where name='one'"
start_agent two
create_app new
[[ -n "$(container new two)" ]] || fail "the new app is not on the second server"
stop new
until_is 'done' operation "$(restore new)"
diff "$WORK/before" <(snapshot new two) || fail "the data on the other server is not the same"
deploy new
[[ "$(on two exec "$(container new two)" cat /data/link)" == hello ]] || fail "the app does not see its data"
log "OK the server was lost, and another one has the data"
