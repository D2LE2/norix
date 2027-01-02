#!/usr/bin/env bash
# A live replica of PostgreSQL on another server (#738), with two servers that have nothing in common: each one
# is a container with its own Docker, and they only meet in the private network (WireGuard).
#
#   1. With one server there is no replica. With two, what is written arrives, and nobody writes in the replica.
#   2. Without TLS nobody enters, and the port is not open outside of the private network.
#   3. The replica takes the place of the main one while an app writes: nothing that was confirmed is lost.
#   4. The server of the main one is killed. The replica takes its place, the app writes again, and what Norix
#      said that was safe is there.
#   5. The dead server returns: its old database never runs again.
#   6. A replica that stays off does not fill the disk.
#
#   test/smoke/postgres-replica.sh
#
# Needs privileged containers. It only removes what it created.
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15447}"
CP_PORT="${CP_PORT:-18347}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done
GATEWAY="$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}')"
export NORIX_CP_URL="http://${GATEWAY}:${CP_PORT}"

WORK="$(mktemp -d)"
PG="norix-smoke-738-$$"
SERVER=norix/test-server:738 WRITER=norix-writer:738
CP_PID=""

log() { printf '[replica %3ds] %s\n' "$SECONDS" "$*"; }
fail() {
  echo "error: $*" >&2
  sql "select status, node_id, last_error from managed_databases; select status, connected, last_error, safe_until, primary_lsn, required_lsn from managed_database_replicas; select name, network_status, network_last_error from nodes" >&2 || true
  echo "--- cp log" >&2; tail -15 "$WORK/cp.log" >&2 || true
  for server in one two; do
    echo "--- $server" >&2
    docker logs --tail 40 "$PG-$server" 2>&1 | grep -v 'level=info\|applying network plan' | tail -20 >&2 || true
    on "$server" ps -a --format '{{.Names}} {{.Status}}' >&2 || true
  done
  exit 1
}
cleanup() {
  [[ -z "$CP_PID" ]] || { kill -9 "$CP_PID" 2>/dev/null || true; wait "$CP_PID" 2>/dev/null || true; }
  docker rm -fv "$PG" "$PG-one" "$PG-two" >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT
until_is() { # WANT SECONDS COMMAND...
  local want="$1" end=$((SECONDS + $2)) got=""
  shift 2
  while ((SECONDS < end)); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 1
  done
  fail "$*: got '$got', want '$want'"
}

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
built() { (cd "$ROOT/$1" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
[[ -n "${NORIX_AGENT_BIN:-}" ]] || NORIX_AGENT_BIN="$(built agent)"
[[ -n "${NORIX_CLI_BIN:-}" ]] || NORIX_CLI_BIN="$(built cli)"

docker build -q -t "$SERVER" - >/dev/null <<'DOCKERFILE'
FROM docker:29-dind AS docker
FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl libgcc-s1 iptables iproute2 kmod nftables procps wireguard-go wireguard-tools
COPY --from=docker /usr/local/bin/ /usr/local/bin/
VOLUME /var/lib/docker
ENTRYPOINT ["dind", "sh", "-c", "rm -f /var/run/docker.pid; dockerd >/var/log/dockerd.log 2>&1 & until docker info >/dev/null 2>&1; do sleep 1; done; exec norix-agent"]
DOCKERFILE
# An app that writes one row each half second.
docker build -q -t "$WRITER" - >/dev/null <<'DOCKERFILE'
FROM postgres:16-alpine
CMD ["sh", "-c", "while :; do psql \"$DATABASE_URL\" -qc \"INSERT INTO visits (who) VALUES ('app')\"; sleep 0.5; done"]
DOCKERFILE
docker save "$WRITER" postgres:16-alpine -o "$WORK/images.tar"

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
until_is 1 60 sql "SELECT 1"
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke' NOSUPERUSER NOBYPASSRLS" >/dev/null
SECRETS_KEY="$(openssl rand -hex 32)"
(cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="${GATEWAY}:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_ALLOW_INSECURE_BOOTSTRAP=1 \
  NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" NORIX_SANDBOX_WARM_POOL_SIZE=0 \
  "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"ReplicaSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
norix() { NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }

on() { docker exec "$PG-$1" docker "${@:2}"; }
start_server() {
  local join; join="$(rpc AgentService/CreateJoinToken "{\"nodeName\":\"$1\",\"ttlSeconds\":3600}" | jq -r .token)"
  docker run -d --privileged --name "$PG-$1" --hostname "$1" -v "$NORIX_AGENT_BIN:/usr/local/bin/norix-agent:ro" -v "$WORK/images.tar:/images.tar:ro" \
    -e NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" -e NORIX_JOIN_TOKEN="$join" -e NORIX_NODE_NAME="$1" \
    -e NORIX_AGENT_WORKDIR=/var/lib/norix-agent -e NORIX_HEARTBEAT_SECS=2 "$SERVER" >/dev/null
  until_is online 90 sql "select status from nodes where name='$1'"
  on "$1" load -qi /images.tar >/dev/null
}

start_server one
PROJECT="$(rpc ProjectService/CreateProject '{"name":"shop"}' | jq -r .project.id)"
DB="$(rpc DatabaseService/CreateManagedDatabase "{\"projectId\":\"$PROJECT\",\"name\":\"shop\",\"memoryLimitMb\":\"512\",\"engine\":\"MANAGED_DATABASE_ENGINE_POSTGRES\"}" | jq -r .database.id)"
short="${DB//-/}"; BOX="norix-mdb-${short:0:12}"
state() { sql "select d.status || ' on ' || n.name from managed_databases d join nodes n on n.id = d.node_id"; }
# ready: and Norix knows how far it is.
replica() { sql "select r.status || case when r.safe_until is null then ', no data' else '' end || ' on ' || n.name from managed_database_replicas r join nodes n on n.id = r.node_id order by r.created_at desc limit 1"; }
query() { on "$1" exec "$BOX" psql -U norix -d shop -Atqc "$2"; }
# What Linux allows to its container (#832).
memory_on() { on "$1" exec "$BOX" sh -c 'cat /sys/fs/cgroup/memory.max 2>/dev/null || cat /sys/fs/cgroup/memory/memory.limit_in_bytes'; }
until_is "ready on one" 90 state
until_is 1 30 query one "SELECT 1"
query one "CREATE TABLE visits (id BIGSERIAL PRIMARY KEY, who TEXT, at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp())"
if norix databases replica add shop 2>"$WORK/out"; then fail "a replica on the same server"; fi
grep -q 'another server' "$WORK/out" || fail "no clear reason: $(cat "$WORK/out")"
log "1. with one server: $(cat "$WORK/out")"

start_server two
until_is 2 90 sql "select count(*) from nodes where network_status='ready' and name in ('one','two')"
STARTED="$(on one inspect -f '{{.State.StartedAt}}' "$BOX")"
URI="$(rpc DatabaseService/RevealManagedDatabaseUri "{\"id\":\"$DB\"}" | jq -r .connectionUri)"
APP="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" --arg i "$WRITER" --arg u "$URI" --arg n "$(sql "select id from nodes where name='one'")" \
  '{workload:{projectId:$p,name:"writer",runtime:1,imageOrSource:$i,sourceKind:"image",containerPort:80,envVars:{DATABASE_URL:$u},preferredNodeId:$n}}')" | jq -r .workload.id)"
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$APP\"},\"containerPort\":80}" >/dev/null
until_is t 60 query one "SELECT count(*) > 3 FROM visits WHERE who = 'app'"

norix databases replica add shop --node two
until_is "ready on two" 90 replica
query one "INSERT INTO visits (who) VALUES ('hello')"
until_is 1 15 query two "SELECT count(*) FROM visits WHERE who = 'hello'"
if query two "INSERT INTO visits (who) VALUES ('wrong')" 2>"$WORK/out"; then fail "the replica accepts writes"; fi
grep -q 'read-only' "$WORK/out" || fail "$(cat "$WORK/out")"
until_is $((512 << 20)) 15 memory_on two
norix databases memory shop 768 >/dev/null
until_is $((768 << 20)) 30 memory_on one
until_is $((768 << 20)) 30 memory_on two
[[ "$(on one inspect -f '{{.State.StartedAt}}' "$BOX")" == "$STARTED" ]] || fail "the main database was restarted"
[[ "$(on one inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$BOX")" == no ]] || fail "Docker can start the main one alone"
log "the replica follows, and only reads: $(cat "$WORK/out")"

PORT="$(sql "select port from managed_database_replicas")" MESH="$(sql "select split_part(wg_address, '/', 1) from nodes where name='one'")"
PASSWORD="${URI#postgres://norix:}"; PASSWORD="${PASSWORD%%@*}"
enter() { on two run --rm -e PGCONNECT_TIMEOUT=5 -e PGPASSWORD="$PASSWORD" postgres:16-alpine psql "host=$1 port=$PORT user=norix dbname=shop sslmode=$2" -Atqc "SELECT 'in'" 2>&1 || true; }
[[ "$(enter "$MESH" disable)" != in ]] || fail "a connection without TLS entered"
[[ "$(enter "$MESH" require)" == in ]] || fail "with TLS: $(enter "$MESH" require)"
PUBLIC="$(docker inspect -f '{{.NetworkSettings.IPAddress}}' "$PG-one" 2>/dev/null || docker inspect -f '{{.NetworkSettings.Networks.bridge.IPAddress}}' "$PG-one")"
[[ "$(enter "$PUBLIC" require)" == *refused* ]] || fail "the port is open outside of the private network: $(enter "$PUBLIC" require)"
log "2. without TLS nobody enters, and the port is only in the private network"

# Writes as fast as it can, and leaves in a file each number that PostgreSQL confirmed.
write_fast() {
  # shellcheck disable=SC2016
  on "$1" exec -d "$BOX" sh -c 'while psql -U norix -d shop -Atqc "INSERT INTO visits (who) VALUES ('"'fast'"') RETURNING id" >>/var/lib/postgresql/data/confirmed 2>/dev/null; do :; done'
}
volume() { sql "select coalesce(nullif(volume_name, ''), '$BOX-data') from $1 $2"; }
confirmed() { on "$1" run --rm -v "$2:/data" postgres:16-alpine cat /data/confirmed; }
write_fast one
until_is t 30 query one "SELECT count(*) > 100 FROM visits WHERE who = 'fast'"
norix databases replica promote shop --yes
until_is "ready on two" 120 state
confirmed one "$BOX-data" | sort >"$WORK/confirmed"
query two "SELECT id FROM visits" | sort >"$WORK/kept"
lost="$(comm -23 "$WORK/confirmed" "$WORK/kept" | wc -l)"
[[ "$lost" == 0 ]] || fail "$lost confirmed rows are not in the new main database"
log "3. a change of server while it writes: $(wc -l <"$WORK/confirmed") confirmed rows, 0 lost"
app_writes_on() { query "$1" "SELECT count(*) > 0 FROM visits WHERE who = 'app' AND at > clock_timestamp() - interval '3 seconds'"; }
until_is t 120 app_writes_on two
until_is two 60 sql "select n.name from workload_replicas r join nodes n on n.id = r.assigned_node_id where r.container_id <> ''"
until_is "" 30 on one ps -aq --filter "name=$BOX"
[[ "$(memory_on two)" == $((768 << 20)) ]] || fail "the new main database has another limit: $(memory_on two)"
log "the app follows it, with the same address, the old one is gone, and the limit of memory stays"

norix databases replica add shop --node one
until_is "ready on one" 90 replica
write_fast two
until_is t 30 query two "SELECT count(*) > 1000 FROM visits WHERE who = 'fast'"
sleep 15 # some reports of both
docker kill "$PG-two" >/dev/null
KILLED=$SECONDS
until_is offline 120 sql "select status from nodes where name='two'"
if norix databases replica promote shop --yes 2>"$WORK/out"; then fail "a change without the word of a person"; fi
grep -q 'can be lost' "$WORK/out" || fail "$(cat "$WORK/out")"
log "4. the server is dead: $(cat "$WORK/out")"
SAFE="$(sql "select safe_until from managed_database_replicas where status='ready'")"
norix databases replica promote shop --yes --primary-is-lost
until_is "ready on one" 60 state
until_is t 120 app_writes_on one
log "the app writes again, $((SECONDS - KILLED)) seconds after the death of the server"
OLD="$(volume managed_database_replicas "where status='old_primary'")"
query one "SELECT id FROM visits" | sort >"$WORK/kept"
[[ "$(sql "select count(*) from audit_events where action='database.replica_promoted' and metadata->>'primary_is_lost'='true' and metadata ? 'safe_until'")" == 1 ]] || fail "it is not in the audit log"

docker start "$PG-two" >/dev/null
until_is online 120 sql "select status from nodes where name='two'"
for _ in $(seq 15); do
  [[ -z "$(on two ps -q --filter "name=$BOX")" ]] || fail "the old main database runs again"
  sleep 1
done
until_is t 30 sql "select stopped from managed_database_replicas where status='old_primary'"
[[ "$(state)" == "ready on one" ]] || fail "$(state)"
log "5. the dead server returned, and there is only one main database"
# The data of the dead one is still there. Everything until SAFE has to be in the new one.
on two run -d --name old -v "$OLD:/var/lib/postgresql/data" postgres:16-alpine >/dev/null
until_is 1 60 on two exec old psql -U norix -d shop -Atqc "SELECT 1"
on two exec old psql -U norix -d shop -Atqc "SELECT id FROM visits WHERE at <= '$SAFE'" | sort >"$WORK/safe"
on two exec old psql -U norix -d shop -Atqc "SELECT id FROM visits" | sort >"$WORK/all"
on two rm -f old >/dev/null
[[ "$(wc -l <"$WORK/safe")" -gt 1000 ]] || fail "only $(wc -l <"$WORK/safe") rows were safe"
[[ "$(comm -23 "$WORK/safe" "$WORK/kept" | wc -l)" == 0 ]] || fail "Norix said that lost rows were safe"
log "$(wc -l <"$WORK/safe") rows were safe and all are there; $(comm -23 "$WORK/all" "$WORK/kept" | wc -l) of the last seconds did not arrive"

norix databases replica add shop --node two
until_is "ready on two" 90 replica
docker kill "$PG-two" >/dev/null
query one "DO \$\$ BEGIN FOR i IN 1..260 LOOP PERFORM pg_logical_emit_message(true, 'x', 'x'); PERFORM pg_switch_wal(); END LOOP; END \$\$" # 4 GB
query one "CHECKPOINT"
# The connection of a dead server ends after a minute without taking data. Then PostgreSQL deletes what is too much.
kept_ok() { [[ "$(on one exec "$BOX" du -sm /var/lib/postgresql/data/pg_wal | cut -f1)" -lt 3200 ]] && echo yes; }
until_is yes 120 kept_ok
kept="$(on one exec "$BOX" du -sm /var/lib/postgresql/data/pg_wal | cut -f1)"
until_is "failed on two" 30 replica
[[ "$(app_writes_on one)" == t ]] || fail "the app does not write"
log "6. 4 GB written with the replica off: the main one keeps $kept MB, and Norix says: $(sql "select last_error from managed_database_replicas where status='failed'")"

docker start "$PG-two" >/dev/null
until_is online 120 sql "select status from nodes where name='two'"
norix databases replica rm shop --yes
until_is 0 60 sql "select count(*) from managed_database_replicas"
until_is 0 30 query one "SELECT count(*) FROM pg_replication_slots"
until_is unless-stopped 30 on one inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$BOX"
! on two volume ls -q | grep "$BOX-data-" | grep -qv "$OLD" || fail "the volume of the replica stays: $(on two volume ls -q)"
! grep -q "$PASSWORD" "$WORK/cp.log" || fail "the password is in the log of the panel"
rpc DatabaseService/DeleteManagedDatabase "{\"id\":\"$DB\"}" >/dev/null
until_is 0 60 sql "select count(*) from managed_databases"
[[ -z "$(on one ps -aq --filter "name=$BOX")" ]] || fail "the deleted database still runs"
log "OK: without a replica, it is again like the others"
