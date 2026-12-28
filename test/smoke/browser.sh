#!/usr/bin/env bash
# Runs the Playwright tests against a real control plane, with its web, and a real agent (#314).
# Needs docker, jq, curl, openssl, the packages of web/ (bun install) and "npx playwright install chromium".
#
#   test/smoke/browser.sh [arguments of playwright test]
#
# Env: NORIX_CP_BIN (with the web inside) and NORIX_AGENT_BIN, built when unset
set -euo pipefail

PG_PORT="${PG_PORT:-55434}"
CP_PORT="${CP_PORT:-18320}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl bun npx; do
  command -v "$tool" >/dev/null || { echo "missing: $tool" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-browser-pg-$$"
EMAIL=browser@norix.test
PASSWORD=BrowserSmoke1!
CP_PID="" AGENT_PID=""
sql() { docker exec -e PGPASSWORD=smoke "$PG" psql -h 127.0.0.1 -U norix -d norix -tAc "$1"; }
cleanup() {
  local code=$? id
  kill $AGENT_PID $CP_PID 2>/dev/null || true
  if [[ "$code" != 0 ]]; then
    echo "--- replicas" >&2
    sql "select w.name, w.status, w.desired_action, wr.replica_index, wr.status, wr.desired_action, wr.desired_generation,
      wr.observed_generation, wr.host_port, wr.assigned_node_id, left(wr.container_id, 12), wr.last_error
      from workloads w left join workload_replicas wr on wr.workload_id = w.id order by w.created_at" >&2 || true
    echo "--- nodes" >&2
    sql "select id, name, status, draining, is_local, memory_free_mb from nodes" >&2 || true
  fi
  # Only what belongs to this run.
  for id in $(sql 'select id from workloads' 2>/dev/null); do
    docker ps -aq --filter "label=norix.workload_id=$id" | xargs -r docker rm -fv >/dev/null || true
  done
  for id in $(sql 'select id from managed_databases' 2>/dev/null); do
    id="${id//-/}"
    docker rm -f "norix-mdb-${id:0:12}" >/dev/null 2>&1 || true
    docker volume rm "norix-mdb-${id:0:12}-data" >/dev/null 2>&1 || true
  done
  for id in $(sql 'select id from projects' 2>/dev/null); do
    docker network rm "norix-p-${id//-/}" >/dev/null 2>&1 || true
  done
  docker rm -fv "$PG" >/dev/null 2>&1 || true
  if [[ "$code" != 0 ]]; then
    tail -n "${LOG_LINES:-25}" "$WORK/cp.log" "$WORK/agent.log" >&2 2>/dev/null || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/web" && bun run build >/dev/null)
  # The copy in the repository is not changed.
  mkdir "$WORK/src"
  cp -r "$ROOT/control-plane" "$WORK/src/"
  rm -rf "$WORK/src/control-plane/internal/webui/dist"
  cp -r "$ROOT/web/dist" "$WORK/src/control-plane/internal/webui/dist"
  (cd "$WORK/src/control-plane" && go build -buildvcs=false -o "$NORIX_CP_BIN" ./cmd/server)
fi
if [[ -z "${NORIX_AGENT_BIN:-}" ]]; then
  NORIX_AGENT_BIN="$(cd "$ROOT/agent" && cargo build --message-format=json-render-diagnostics \
    | jq -r 'select(.executable != null) | .executable' | tail -1)"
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
  NORIX_WEB_SHELL=1 NORIX_NODE_HOST_SHELL=1 \
  "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"browser\",\"adminName\":\"Browser\",\"adminEmail\":\"$EMAIL\",\"adminPassword\":\"$PASSWORD\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
JOIN="$(norix_rpc_ok v1.AgentService/CreateJoinToken '{"nodeName":"browser","ttlSeconds":3600}' "$TOKEN" | jq -r .token)"
NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=browser \
  NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 NORIX_NODE_HOST_SHELL=1 "$NORIX_AGENT_BIN" >"$WORK/agent.log" 2>&1 &
AGENT_PID=$!
for _ in $(seq 120); do
  [[ "$(sql "select count(*) from nodes where status='online' and docker_socket")" == 1 ]] && break
  sleep 0.5
done

# A user of another organization, where 2FA is mandatory, with the same password (#504).
sql "WITH org AS (INSERT INTO organizations (name, slug, mandatory_2fa) VALUES ('2fa', '2fa', true) RETURNING id)
  INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
  SELECT org.id, '2fa@norix.test', '2fa@norix.test', '2FA', 'owner', users.password_hash FROM org, users" >/dev/null

cd "$ROOT/web"
NORIX_E2E=1 NORIX_E2E_FULL=1 NORIX_E2E_BASE_URL="$NORIX_CP_URL" NORIX_E2E_API_URL="$NORIX_CP_URL" \
  NORIX_E2E_EMAIL="$EMAIL" NORIX_E2E_PASSWORD="$PASSWORD" \
  NORIX_E2E_2FA_EMAIL=2fa@norix.test NORIX_E2E_2FA_PASSWORD="$PASSWORD" \
  npx playwright test --reporter=list "$@"
