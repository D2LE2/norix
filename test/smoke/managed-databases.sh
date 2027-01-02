#!/usr/bin/env bash
# Managed databases smoke (#511, #512): for each engine, saves a value, makes a backup, deletes the
# value and restores it. Automatic backups run on time and the old ones go (#522). Then an app connects with the address that Norix shows.
#
#   test/smoke/managed-databases.sh
#   ENGINES="postgres redis" S3=0 test/smoke/managed-databases.sh
#
# Runs both processes on this host, with a disposable Postgres and its own ports. It only removes
# what it created.
#
# Env: ENGINES, APP_IMAGE (with psql), S3 (1: also through an S3 server), TERRAFORM (1: also its provider),
#      NORIX_CP_BIN, NORIX_AGENT_BIN (built when unset)
set -euo pipefail

ENGINES="${ENGINES:-postgres mysql mariadb redis}"
S3="${S3:-1}"
TERRAFORM="${TERRAFORM:-0}"
PG_PORT="${PG_PORT:-15433}"
CP_PORT="${CP_PORT:-18316}"
S3_PORT="${S3_PORT:-18317}"
APP_IMAGE="${APP_IMAGE:-postgres:16-alpine}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

for tool in docker jq curl openssl python3; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-512-$$"
CP_PID="" AGENT_PID="" S3_PID="" PROJECTS=""

log() { printf '[managed-databases] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  echo "--- agent log" >&2; tail -30 "$WORK/agent.log" >&2 || true
  echo "--- replicas" >&2
  sql "select w.name, w.status, wr.status, wr.assigned_node_id, wr.last_error from workloads w left join workload_replicas wr on wr.workload_id = w.id" >&2 || true
  sql "select name, status, memory_free_mb from nodes" >&2 || true
  echo "--- control plane log" >&2; tail -15 "$WORK/cp.log" >&2 || true
  exit 1
}
cleanup() {
  local pid id
  for pid in $AGENT_PID $CP_PID $S3_PID; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  for id in $(sql "select id from managed_databases" 2>/dev/null); do
    docker rm -f "$(container "$id")" >/dev/null 2>&1 || true
    docker volume rm "$(container "$id")-data" >/dev/null 2>&1 || true
  done
  for id in $(sql "select id from workloads" 2>/dev/null); do
    docker ps -aq --filter "label=norix.workload_id=$id" | xargs -r docker rm -fv >/dev/null
  done
  for id in $PROJECTS; do docker network ls -q --filter "name=norix-p-${id//-/}" | xargs -r docker network rm >/dev/null 2>&1 || true; done
  docker rm -fv "$PG" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
container() { local hex="${1//-/}"; echo "norix-mdb-${hex:0:12}"; }
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
# Polls until the command prints the value.
until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 240); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    [[ "$want" != "done " || "$got" != failed* ]] || fail "$got"
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
if [[ -z "${NORIX_AGENT_BIN:-}" ]]; then
  NORIX_AGENT_BIN="$(cd "$ROOT/agent" && cargo build --message-format=json-render-diagnostics \
    | jq -r 'select(.executable != null) | .executable' | tail -1)"
fi

S3_ENV=()
if [[ "$S3" == 1 ]]; then
  # Keeps the objects in a directory. The signature is checked in the Go tests.
  mkdir "$WORK/s3"
  python3 - "$S3_PORT" "$WORK/s3" >"$WORK/s3.log" 2>&1 <<'PY' &
import http.server, os, sys
class Handler(http.server.BaseHTTPRequestHandler):
    def path_of(self):
        assert "X-Amz-Signature=" in self.path
        return os.path.join(sys.argv[2], self.path.split("?")[0].strip("/").replace("/", "_"))
    def do_PUT(self):
        data = self.rfile.read(int(self.headers["Content-Length"]))
        open(self.path_of(), "wb").write(data)
        self.send_response(200); self.send_header("Content-Length", "0"); self.end_headers()
    def do_GET(self):
        data = open(self.path_of(), "rb").read()
        self.send_response(200); self.send_header("Content-Length", str(len(data))); self.end_headers()
        self.wfile.write(data)
    def do_DELETE(self):
        os.remove(self.path_of())
        self.send_response(204); self.end_headers()
http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
PY
  S3_PID=$!
  S3_ENV=(NORIX_BACKUP_S3_BUCKET=norix "NORIX_BACKUP_S3_ENDPOINT=http://127.0.0.1:${S3_PORT}"
    NORIX_BACKUP_S3_ACCESS_KEY_ID=smoke NORIX_BACKUP_S3_SECRET_ACCESS_KEY=smoke)
fi

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
for _ in $(seq 60); do sql 'select 1' >/dev/null 2>&1 && break; sleep 0.5; done
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
(cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none \
  NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
  NORIX_SANDBOX_WARM_POOL_SIZE=0 "${S3_ENV[@]}" "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"ManagedSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"smoke","ttlSeconds":3600}' | jq -r .token)"
start_agent() {
  env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=smoke \
    NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
  AGENT_PID=$!
}
start_agent
until_is 1 sql "select count(*) from nodes where status='online' and docker_socket"
PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
OTHER="$(rpc ProjectService/CreateProject '{"name":"other"}' | jq -r .project.id)"
PROJECTS="$PROJECT $OTHER"
STAGING="$(rpc ProjectService/CreateEnvironment "{\"projectId\":\"$PROJECT\",\"name\":\"Staging\"}" | jq -r .environment.id)"

declare -A DB URI
status() { sql "select status from managed_databases where id='$1'"; }
last_operation() { sql "select status || ' ' || error from managed_database_operations where database_id='$1' order by created_at desc limit 1"; }
until_failed() { until_is failed sql "select status from managed_database_operations where database_id='$1' order by created_at desc limit 1"; }
# Runs a command of the engine inside its container and prints the answer.
query() {
  local engine="$1" name; name="$(container "${DB[$1]}")"
  case "$engine" in
    postgres) docker exec "$name" psql -U norix -d smoke_postgres -Atqc "$2" ;;
    mysql) docker exec "$name" sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" exec mysql -u norix -N smoke_mysql -e "$1"' _ "$2" ;;
    mariadb) docker exec "$name" sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" exec mariadb -u norix -N smoke_mariadb -e "$1"' _ "$2" ;;
    redis) docker exec "$name" sh -c 'redis-cli '"$2" ;;
  esac
}
save() { [[ $1 == redis ]] && echo "SET note $2" || echo "INSERT INTO notes VALUES ('$2')"; }
read_all() { [[ $1 == redis ]] && echo "GET note" || echo "SELECT text FROM notes"; }

uses() { curl -fsS -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/databases/$1/usage" | jq ".now | .memory > 1000000 and .memory_limit == $2"; }
set_memory() { rpc DatabaseService/SetManagedDatabaseMemory "{\"id\":\"$1\",\"memoryLimitMb\":\"$2\"}" >/dev/null; }
# What Linux allows to the container, which is not what Docker has in its settings.
allowed() { docker exec "$(container "$1")" sh -c 'cat /sys/fs/cgroup/memory.max 2>/dev/null || cat /sys/fs/cgroup/memory/memory.limit_in_bytes'; }
free_again() { [[ "$(allowed "$1")" -ge $(($(awk '/MemTotal/ {print int($2 / 1024)}' /proc/meminfo) << 20)) ]] && echo yes; }
process() { docker inspect -f '{{.State.Pid}} {{.State.StartedAt}}' "$(container "$1")"; }
MB512=$((512 << 20))
for engine in $ENGINES; do
  DB[$engine]="$(rpc DatabaseService/CreateManagedDatabase \
    "{\"projectId\":\"$PROJECT\",\"name\":\"smoke-$engine\",\"memoryLimitMb\":\"512\",\"engine\":\"MANAGED_DATABASE_ENGINE_${engine^^}\"}" | jq -r .database.id)"
done
for engine in $ENGINES; do
  id="${DB[$engine]}"
  until_is ready status "$id"
  # The container is ready before the engine: MySQL needs some seconds the first time.
  case "$engine" in
    redis) until_is PONG query redis PING ;;
    *) until_is 1 query "$engine" "SELECT 1"; query "$engine" "CREATE TABLE notes (text VARCHAR(50))" ;;
  esac
  # It starts with 512 MB. The limit goes and comes back while it runs, and the panel shows it (#820, #832).
  until_is "$MB512" allowed "$id"
  first="$(process "$id")"
  set_memory "$id" 0
  until_is yes free_again "$id"
  until_is true uses "$id" 0
  set_memory "$id" 512
  until_is "$MB512" allowed "$id"
  until_is true uses "$id" "$MB512"
  [[ "$(process "$id")" == "$first" ]] || fail "$engine: a change of memory started it again"
  query "$engine" "$(save "$engine" before)" >/dev/null
  rpc DatabaseService/BackupManagedDatabase "{\"id\":\"$id\"}" >/dev/null
  until_is "done " last_operation "$id"
  if [[ "$engine" == redis ]]; then query redis "SET note after" >/dev/null
  else query "$engine" "DELETE FROM notes" >/dev/null; query "$engine" "$(save "$engine" after)" >/dev/null; fi
  # With S3, the copy of the server is not needed.
  [[ "$S3" != 1 ]] || rm -f "$WORK/agent/db-backups/$id/"*.dump
  rpc DatabaseService/RestoreManagedDatabase "{\"id\":\"$id\"}" >/dev/null
  until_is "done " last_operation "$id"
  until_is before query "$engine" "$(read_all "$engine")"
  # Also after a restart, when Redis reads its files again.
  docker restart "$(container "$id")" >/dev/null
  until_is before query "$engine" "$(read_all "$engine")"
  [[ "$(allowed "$id")" == "$MB512" ]] || fail "$engine: the limit did not stay after a restart"
  # A damaged file does not change the data. Redis finds the extra bytes only when it starts, so
  # there it also proves that the previous data comes back.
  file="$(ls "$WORK/agent/db-backups/$id/"*.dump)"
  if [[ "$engine" == redis ]]; then printf 'these bytes are not a redis command' >>"$file"; else truncate -s -60 "$file"; fi
  query "$engine" "$(save "$engine" later)" >/dev/null
  rpc DatabaseService/RestoreManagedDatabase "{\"id\":\"$id\"}" >/dev/null
  until_failed "$id"
  [[ "$(query "$engine" "$(read_all "$engine")" | tail -1)" == later ]] || fail "$engine: a damaged backup changed the data"
  log "$engine: backup and restore OK; a damaged file is refused: $(last_operation "$id" | cut -c1-160)"
  query "$engine" "$([[ $engine == redis ]] && echo "SET note before" || echo "DELETE FROM notes WHERE text='later'")" >/dev/null
done

# A full Redis refuses new data, and it goes on with what it has (#832).
if [[ -n "${DB[redis]:-}" ]]; then
  id="${DB[redis]}"
  set_memory "$id" 64
  until_is $((64 << 20)) allowed "$id"
  until_is $(((64 << 20) / 10 * 8)) sh -c "docker exec $(container "$id") redis-cli config get maxmemory | tail -1"
  first="$(process "$id")"
  # shellcheck disable=SC2016
  full="$(docker exec "$(container "$id")" sh -c 'awk "BEGIN { v = sprintf(\"%1000s\", \"\"); gsub(\" \", \"a\", v); for (i = 0; i < 100000; i++) print \"SET fill\" i \" \" v }" | redis-cli | grep -m1 OOM' || true)"
  [[ "$full" == *OOM* ]] || fail "redis: it took more than its memory: $full"
  [[ "$(query redis "GET note")" == before && "$(process "$id")" == "$first" ]] || fail "redis: it did not survive a full memory"
  docker exec "$(container "$id")" sh -c "redis-cli --scan --pattern 'fill*' | xargs redis-cli unlink" >/dev/null
  set_memory "$id" 512
  log "redis: full, it refuses new data and goes on"
fi

# A backup while an app writes (#739): what one transaction wrote in two tables is there in both, or in none.
if [[ -n "${DB[mariadb]:-}" ]]; then
  id="${DB[mariadb]}"
  query mariadb "CREATE TABLE a_first (n INT) ENGINE=InnoDB; CREATE TABLE m_large (t TEXT) ENGINE=InnoDB; CREATE TABLE z_last (n INT) ENGINE=InnoDB;
    INSERT INTO m_large SELECT REPEAT('x', 500) FROM seq_1_to_200000"
  # shellcheck disable=SC2016
  docker exec -d "$(container "$id")" sh -c 'i=0; while [ ! -e /tmp/stop ]; do i=$((i+1)); echo "BEGIN; INSERT INTO a_first VALUES ($i); INSERT INTO z_last VALUES ($i); COMMIT;"; done | MYSQL_PWD="$MYSQL_PASSWORD" mariadb -u norix smoke_mariadb'
  until_is 1 query mariadb "SELECT COUNT(*) > 100 FROM z_last"
  rpc DatabaseService/BackupManagedDatabase "{\"id\":\"$id\"}" >/dev/null
  until_is "done " last_operation "$id"
  docker exec "$(container "$id")" touch /tmp/stop
  sleep 2
  total="$(query mariadb "SELECT COUNT(*) FROM z_last")"
  rpc DatabaseService/RestoreManagedDatabase "{\"id\":\"$id\"}" >/dev/null
  until_is "done " last_operation "$id"
  read -r first last <<<"$(query mariadb "SELECT (SELECT COUNT(*) FROM a_first), (SELECT COUNT(*) FROM z_last)")"
  ((first == last && last > 100 && last < total)) || fail "mariadb: $first and $last rows of $total: the backup has half of a transaction"
  query mariadb "DROP TABLE a_first, m_large, z_last"
  log "mariadb: a backup while an app writes has whole transactions ($last of $total)"
fi

# A failure is a failure, and there is no file that looks like a backup.
engine="${ENGINES%% *}" id="${DB[${ENGINES%% *}]}"
files() { find "$WORK/agent/db-backups/$id" -type f ! -name 'restored-*' | wc -l; }
before="$(files)"
docker pause "$(container "$id")" >/dev/null
rpc DatabaseService/BackupManagedDatabase "{\"id\":\"$id\"}" >/dev/null
until_failed "$id"
docker unpause "$(container "$id")" >/dev/null
[[ "$(files)" == "$before" ]] || fail "a failed backup left a file"
until_is ready status "$id"
log "failed backup is reported: $(last_operation "$id")"

# Automatic backups: each turn makes one, only the last one stays, and the ones by hand are not touched.
# The control plane looks every 20 seconds.
rpc DatabaseService/SetManagedDatabaseBackups "{\"id\":\"$id\",\"schedule\":\"0 0 1 1 *\",\"keep\":1}" >/dev/null
objects() { [[ "$S3" != 1 ]] || find "$WORK/s3" -name "*${id}*" | wc -l; }
by_hand="$(files)" by_hand_s3="$(objects)"
for turn in 1 2; do
  sql "update managed_databases set backup_next_at=now() where id='$id'" >/dev/null
  until_is "$turn" sql "select count(*) from audit_events where action='database.backup' and resource_id='$id' and actor_email is null"
  until_is "done " last_operation "$id"
done
until_is 1 sql "select count(*) from managed_database_operations where database_id='$id' and scheduled"
[[ "$(files)" == $((by_hand + 1)) ]] || fail "files: $(files), by hand: $by_hand"
[[ "$S3" != 1 || "$(objects)" == $((by_hand_s3 + 1)) ]] || fail "objects in S3: $(objects), by hand: $by_hand_s3"
log "automatic backups: one for each turn, and the old one is deleted"

# An app of the project connects with the address that Norix gives; another project does not.
for engine in $ENGINES; do
  URI[$engine]="$(rpc DatabaseService/RevealManagedDatabaseUri "{\"id\":\"${DB[$engine]}\"}" | jq -r .connectionUri)"
done
app() {
  local id
  id="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$1" --arg i "$APP_IMAGE" --arg u "${URI[postgres]:-none}" --arg e "${2:-}" \
    '{workload:{projectId:$p,environmentId:$e,name:"app",imageOrSource:$i,replicas:1,envVars:{POSTGRES_PASSWORD:"x",DATABASE_URL:$u}}}')" | jq -r .workload.id)"
  rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$id\"},\"containerPort\":5432}" >/dev/null
  [[ -n "$id" && "$id" != null ]] || fail "the app was not created"
  echo "$id"
}
app_container() { docker ps -q --filter "label=norix.workload_id=$1" | head -1; }
MINE="$(app "$PROJECT")"
THEIRS="$(app "$OTHER")"
TEST_APP="$(app "$PROJECT" "$STAGING")" # the same name, in another environment (#616)
for id in "$MINE" "$THEIRS" "$TEST_APP"; do
  for _ in $(seq 240); do [[ -n "$(app_container "$id")" ]] && break; sleep 0.5; done
  [[ -n "$(app_container "$id")" ]] || fail "the app did not start"
done
for engine in $ENGINES; do
  case "$engine" in
    postgres) client=(docker exec APP sh -c 'PGCONNECT_TIMEOUT=5 psql "$DATABASE_URL" -Atqc "SELECT text FROM notes"') ;;
    redis) client=(docker run --rm --network container:APP redis:7-alpine redis-cli --no-auth-warning -u "${URI[redis]}" GET note) ;;
    mysql | mariadb)
      image=mysql:8.4 rest="${URI[$engine]#mysql://norix:}"
      [[ "$engine" == mysql ]] || image=mariadb:11.8
      client=(docker run --rm --network container:APP -e "MYSQL_PWD=${rest%%@*}" "$image"
        "$engine" -h "$(sed -E 's/.*@([^:]+):.*/\1/' <<<"$rest")" -u norix -N "smoke_$engine" -e "SELECT text FROM notes")
      # Without the password, nobody enters.
      nobody=("${client[@]/MYSQL_PWD=*/MYSQL_PWD=}")
      if out="$("${nobody[@]/APP/$(app_container "$MINE")}" 2>&1)"; then fail "$engine without a password: $out"; fi
      ;;
  esac
  until_is before "${client[@]/APP/$(app_container "$MINE")}"
  if out="$("${client[@]/APP/$(app_container "$THEIRS")}" 2>&1)"; then fail "another project reached $engine: $out"; fi
  if out="$("${client[@]/APP/$(app_container "$TEST_APP")}" 2>&1)"; then fail "Staging reached the $engine of Production: $out"; fi
  log "$engine: the app connects, another project and another environment do not"
done

# Staging has a database with the same name, and its app reaches it (#616).
engine="${ENGINES%% *}"
if [[ "$engine" == postgres ]]; then
  STAGING_DB="$(rpc DatabaseService/CreateManagedDatabase \
    "{\"projectId\":\"$PROJECT\",\"environmentId\":\"$STAGING\",\"name\":\"smoke-postgres\",\"engine\":\"MANAGED_DATABASE_ENGINE_POSTGRES\"}" | jq -r .database.id)"
  until_is ready status "$STAGING_DB"
  uri="$(rpc DatabaseService/RevealManagedDatabaseUri "{\"id\":\"$STAGING_DB\"}" | jq -r .connectionUri)"
  connects() { docker exec -e PGCONNECT_TIMEOUT=5 "$(app_container "$1")" psql "$uri" -Atqc 'SELECT 1'; }
  until_is 1 connects "$TEST_APP"
  if connects "$MINE" >/dev/null 2>&1; then fail "Production reached the database of Staging"; fi
  log "Staging: its app reaches its own database, and Production does not"
fi

# A service of the catalog with its database, in one call (#329).
if [[ -n "${DB[mariadb]:-}" ]]; then
  BLOG="$(rpc ProjectService/DeployAppTemplate "{\"projectId\":\"$PROJECT\",\"templateId\":\"wordpress\",\"workloadName\":\"blog\"}" | jq -r .workload.id)"
  until_is ready sql "select status from managed_databases where name='blog-db'"
  installs() { docker exec "$(app_container "$BLOG")" curl -sL http://127.0.0.1/ | grep -c 'wp-core-ui' ; }
  until_is 1 installs
  [[ "$(sql "select backup_schedule from managed_databases where name='blog-db'")" == "0 3 * * *" ]] || fail "the database of WordPress has no backups"
  answer="$(norix_rpc v1.ProjectService/DeployAppTemplate "{\"projectId\":\"$PROJECT\",\"templateId\":\"wordpress\",\"workloadName\":\"blog\"}" "$TOKEN" 2>/dev/null)"
  [[ "$(jq -r .code <<<"$answer")" == invalid_argument && "$answer" == *blog-db* ]] || fail "a second blog: $answer"
  log "WordPress: one call makes the app and its database, and its page asks for the name of the site"
fi

# The Terraform provider creates, deploys, changes and deletes an app on the same server (#334).
if [[ "$TERRAFORM" == 1 ]]; then
  # The test library would download Terraform with a signing key that has expired.
  export TF_ACC_TERRAFORM_PATH="${TF_ACC_TERRAFORM_PATH:-$(command -v terraform)}"
  (cd "$ROOT/terraform-provider-norix" && TF_ACC=1 NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" \
    go test ./internal/provider -run TestAcc -count=1 -timeout 10m) || fail "the Terraform provider"
  log "Terraform: OK"
fi

# Norix does not create MongoDB databases, and says so (#347).
answer="$(norix_rpc v1.DatabaseService/CreateManagedDatabase \
  "{\"projectId\":\"$PROJECT\",\"name\":\"mongo\",\"engine\":\"MANAGED_DATABASE_ENGINE_MONGODB\"}" "$TOKEN" 2>/dev/null)"
[[ "$(jq -r .code <<<"$answer")" == invalid_argument ]] || fail "MongoDB: $answer"
[[ "$(sql "select count(*) from managed_databases where name='mongo'")" == 0 ]] || fail "MongoDB left a database"

# Deleting removes the container and the record. The data stays on the server.
for engine in $ENGINES; do
  id="${DB[$engine]}" name="$(container "${DB[$engine]}")"
  rpc DatabaseService/DeleteManagedDatabase "{\"id\":\"$id\"}" >/dev/null
  until_is 0 sql "select count(*) from managed_databases where id='$id'"
  [[ -z "$(docker ps -aq --filter "name=^$name\$")" ]] || fail "$engine: the container is still there"
  docker volume inspect "$name-data" >/dev/null || fail "$engine: the data is gone"
  docker volume rm "$name-data" >/dev/null
  log "$engine: deleted, and its data stayed on the server"
done
log OK
