#!/usr/bin/env bash
# The audit log in another system (#485): the panel is killed three times while people work, and every event
# arrives, with a good signature.
#
#   test/smoke/audit-export.sh
#
# Runs a control plane on this host. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15443}"
CP_PORT="${CP_PORT:-18361}"
HTTP_PORT="${HTTP_PORT:-18362}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl python3; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-485-$$"
CP_PID="" HTTP_PID=""
log() { printf '[audit] %s\n' "$*"; }
fail() { echo "error: $*" >&2; echo "--- cp log" >&2; tail -25 "$WORK/cp.log" >&2 || true; exit 1; }
stop() { [[ -z "$1" ]] || { kill -9 "$1" 2>/dev/null || true; wait "$1" 2>/dev/null || true; }; }
cleanup() {
  stop "$CP_PID"; stop "$HTTP_PID"
  docker rm -fv "$PG" >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
[[ -n "${NORIX_CLI_BIN:-}" ]] || NORIX_CLI_BIN="$(cd "$ROOT/cli" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1)"

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 120); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null

touch "$WORK/key" "$WORK/lines"
python3 - "$HTTP_PORT" "$WORK" >"$WORK/http.log" 2>&1 <<'PY' &
import hashlib, hmac, http.server, sys, time
work = sys.argv[2]
class Handler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"]))
        key = open(f"{work}/key").read().strip().encode()
        stamp, given = (part.split("=", 1)[1] for part in self.headers["X-Norix-Signature"].split(","))
        good = hmac.new(key, stamp.encode() + b"." + body, hashlib.sha256).hexdigest()
        open(f"{work}/{'lines' if hmac.compare_digest(good, given) else 'bad'}", "ab").write(body)
        time.sleep(0.3)  # long enough for the panel to die in the middle
        self.send_response(204); self.end_headers()
http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler).serve_forever()
PY
HTTP_PID=$!

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
start_panel() {
  (cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none \
    NORIX_GIT_SSRF_ALLOWLIST=127.0.0.1 NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 \
    NORIX_BACKUP_DIR="$WORK/backups" "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1) &
  CP_PID=$!
  wait_http_ok "$NORIX_CP_URL/healthz" 60
}
start_panel
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"AuditExport1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
cli() { env NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }

FIRST="$(sql 'select coalesce(max(id), 0) from audit_events')"
cli --output json audit add --name siem --kind webhook --address "http://127.0.0.1:$HTTP_PORT/in?key=url-s3cret" | jq -r .signingSecret >"$WORK/key"
work() { for i in $(seq 8); do rpc ProjectService/CreateProject "{\"name\":\"$1-$i\"}" >/dev/null; done; }
for round in 1 2 3; do
  work "round$round"
  sleep "$((round * 2))"
  work "again$round"
  stop "$CP_PID"; start_panel
done
work last
expected() { sql "select string_agg(id::text, ' ' order by id) from audit_events where id > $FIRST"; }
arrived() { jq -r .id "$WORK/lines" | sort -n | uniq | paste -sd' '; }
until_is "$(expected)" arrived
[[ ! -e "$WORK/bad" ]] || fail "a delivery had a wrong signature"
count="$(expected | wc -w)"
((count >= 56)) || fail "only $count events: the test did not do its work"
jq -se 'all(.[]; .schema=="norix.audit.v1" and .action != "" and (.organization_id|length)==36)' "$WORK/lines" >/dev/null || fail "an event has another form"
until_is 1 bash -c "env NORIX_API='$NORIX_CP_URL' NORIX_TOKEN='$TOKEN' '$NORIX_CLI_BIN' audit ls | grep -c ': [0-9]* sent, 0 waiting\$'"
! grep -q 's3cret' "$WORK/cp.log" "$WORK/lines" || fail "a key is in a log"
log "$count events with the panel killed three times: all of them arrived, $(wc -l <"$WORK/lines") deliveries of an event"
log OK
