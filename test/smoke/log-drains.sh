#!/usr/bin/env bash
# The logs of the apps outside of Norix (#481): an app that counts sends its lines to a server of this test,
# signed, and to an OpenTelemetry Collector. The first one is stopped for a while: the app goes on, what waits
# has a limit, and the lines arrive later.
#
#   test/smoke/log-drains.sh
#
# Runs a control plane and an agent on this host. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -Eeuo pipefail # E: the trap of ERR also sees the functions

PG_PORT="${PG_PORT:-15441}"
CP_PORT="${CP_PORT:-18341}"
HTTP_PORT="${HTTP_PORT:-18342}"
OTLP_PORT="${OTLP_PORT:-18343}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl python3; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-481-$$" COLLECTOR="norix-smoke-481-otel-$$"
CP_PID="" AGENT_PID="" HTTP_PID="" PROJECT="" WORKLOAD=""

log() { printf '[drains] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  for name in cp agent; do echo "--- $name log" >&2; tail -60 "$WORK/$name.log" >&2 || true; done
  docker logs --tail 20 "$COLLECTOR" >&2 || true
  exit 1
}
stop() { [[ -z "$1" ]] || { kill -9 "$1" 2>/dev/null || true; wait "$1" 2>/dev/null || true; }; }
cleanup() {
  stop "$AGENT_PID"; stop "$CP_PID"; stop "$HTTP_PID"
  [[ -z "$WORKLOAD" ]] || docker ps -aq --filter "label=norix.workload_id=$WORKLOAD" | xargs -r docker rm -fv >/dev/null
  [[ -z "$PROJECT" ]] || docker network rm "norix-p-${PROJECT//-/}" >/dev/null 2>&1 || true
  docker rm -fv "$PG" "$COLLECTOR" >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT
trap 'fail "line $LINENO: $BASH_COMMAND"' ERR

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
built() { (cd "$ROOT/$1" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
[[ -n "${NORIX_AGENT_BIN:-}" ]] || NORIX_AGENT_BIN="$(built agent)"
[[ -n "${NORIX_CLI_BIN:-}" ]] || NORIX_CLI_BIN="$(built cli)"

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
cat >"$WORK/otel.yaml" <<'YAML'
receivers: { otlp: { protocols: { http: { endpoint: "0.0.0.0:4318" } } } }
exporters: { debug: { verbosity: detailed } }
service:
  telemetry: { metrics: { level: none } }
  pipelines:
    logs: { receivers: [otlp], exporters: [debug] }
    metrics: { receivers: [otlp], exporters: [debug] }
YAML
chmod 755 "$WORK" && chmod 644 "$WORK/otel.yaml"
docker run -d --name "$COLLECTOR" -p "127.0.0.1:${OTLP_PORT}:4318" -v "$WORK/otel.yaml:/etc/otelcol/config.yaml:ro" \
  otel/opentelemetry-collector:0.140.0 >/dev/null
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
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null

# Saves the lines that have a good signature, and stops the test on a bad one.
start_http() {
  python3 - "$HTTP_PORT" "$WORK" >>"$WORK/http.log" 2>&1 <<'PY' &
import hashlib, hmac, http.server, sys
work = sys.argv[2]
class Handler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        key = open(f"{work}/key").read().strip().encode()
        stamp, given = (part.split("=", 1)[1] for part in self.headers["X-Norix-Signature"].split(","))
        good = hmac.new(key, stamp.encode() + b"." + body, hashlib.sha256).hexdigest()
        ok = hmac.compare_digest(good, given) and self.headers["Authorization"] == "Bearer drain-s3cret"
        open(f"{work}/{'lines' if ok else 'bad'}", "ab").write(body)
        self.send_response(200); self.send_header("Content-Length", "0"); self.end_headers()
http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
PY
  HTTP_PID=$!
}
touch "$WORK/key" "$WORK/lines"
start_http

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
(cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none \
  NORIX_GIT_SSRF_ALLOWLIST=127.0.0.1 \
  NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
  "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"LogDrainsSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
cli() { env NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one NORIX_LOG_DRAIN_BUFFER_MB=1 \
  NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
AGENT_PID=$!
until_is 1 sql "select count(*) from nodes where name='one' and status='online' and docker_socket"

PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
printf 'Bearer drain-s3cret\n' >"$WORK/authorization"
answer="$(cli --output json drains add --name server --kind http --address "http://127.0.0.1:$HTTP_PORT/in?token=url-s3cret" --header "Authorization=@$WORK/authorization")"
jq -r .signingSecret <<<"$answer" >"$WORK/key"
DRAIN="$(jq -r .drain.id <<<"$answer")"
cli drains add --name collector --kind otlp --address "http://127.0.0.1:$OTLP_PORT" --project "$PROJECT" --logs --metrics --traces >/dev/null
[[ "$(rpc MetricsService/ListLogDrains '{}')" != *s3cret* ]] || fail "the list shows a key"

# 200 lines each second.
WORKLOAD="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" '{workload:{projectId:$p, name:"web", imageOrSource:"nginx:alpine", runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:64, containerPort:80}}')" | jq -r .workload.id)"
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$WORKLOAD\"},\"containerPort\":80}" >/dev/null
until_is running sql "select status from workload_replicas where workload_id='$WORKLOAD'"
CONTAINER="$(docker ps -q --filter "label=norix.workload_id=$WORKLOAD")"
[[ "$(docker exec "$CONTAINER" printenv OTEL_EXPORTER_OTLP_TRACES_ENDPOINT)" == "http://127.0.0.1:$OTLP_PORT/v1/traces" ]] || fail "the app does not know where its traces go"
write() { # from to
  docker exec "$CONTAINER" sh -c "i=$1; while [ \$i -le $2 ]; do echo \"line \$i of the smoke\" >/proc/1/fd/1; i=\$((i+1)); done"
}
arrived() { jq -r 'select(.app=="web") | .message' "$WORK/lines" | grep -oE '^line [0-9]+ of' | awk '{print $2}' | sort -n | uniq | awk -v a="$1" -v b="$2" '$1>=a && $1<=b' | wc -l; }
write 1 1000
until_is 1000 arrived 1 1000
[[ ! -e "$WORK/bad" ]] || fail "a delivery had a wrong signature"
jq -se --arg p "$PROJECT" --arg w "$WORKLOAD" 'all(.[]; .project_id==$p and .app_id==$w and .node=="one" and .project=="smoke" and (.organization_id|length)==36)' "$WORK/lines" >/dev/null || fail "a line does not say where it comes from"
log "1000 lines arrived, each with its project and its app, and a good signature"
collector() { docker logs "$COLLECTOR" 2>&1 | grep -c "$1" | awk '{print ($1>0) ? "yes" : "no"}'; }
until_is yes collector 'Body: Str(line 1000 of the smoke)'
until_is yes collector 'Name: container.memory.usage'
until_is yes collector "norix.workload.id: Str($WORKLOAD)"
log "the collector has the lines and the memory of the app"

stop "$HTTP_PID"; HTTP_PID=""
write 1001 2000
# More than the 512 KiB that each one of the two drains can keep.
docker exec "$CONTAINER" sh -c 'for i in $(seq 4000); do echo "filler $i xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" >/proc/1/fd/1; done'
write 2001 2100
sleep 12
size="$(du -sb "$WORK/agent/log-drains" | cut -f1)"
((size < 1400000)) || fail "$size bytes wait on the disk"
[[ "$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' "$CONTAINER")" == "true 0" ]] || fail "the app noticed it"
start_http
until_is 100 arrived 2001 2100
until_is 1 sql "select count(*) from log_drain_nodes where drain_id='$DRAIN' and dropped > 0 and failed > 0 and last_error='' and waiting_bytes=0"
log "without the server: the app went on, $size bytes waited, the oldest lines were lost and counted, and the newest arrived"
cli drains ls | grep -E 'one: [0-9]+ sent, [1-9][0-9]* lost' >/dev/null || fail "the CLI does not say what was lost"

grep -rlE 'drain-s3cret|url-s3cret' "$WORK/cp.log" "$WORK/agent.log" && fail "a key is in a log"
[[ -z "$(sql "select 1 from audit_events where metadata::text ~ 's3cret'")" ]] || fail "a key is in the audit"
cli drains off "$DRAIN" >/dev/null
for id in $(sql "select id from log_drains"); do cli drains delete "$id" --yes >/dev/null; done
until_is gone bash -c "[[ -e '$WORK/agent/log-drains' ]] && echo there || echo gone"
log "without drains, nothing is left on the node"
log OK
