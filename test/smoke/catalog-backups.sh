#!/usr/bin/env bash
# Each service of the catalog comes back from a backup of Norix with its data (#798), with the real panel and agent:
# control-plane/internal/apptemplates/backup_test.go.
#
#   test/smoke/catalog-backups.sh                     # all of them: it downloads many GB
#   SERVICES="ghost|gitea" test/smoke/catalog-backups.sh
#
# It only removes what it created.
#
# Env: SERVICES, AT_ONCE, NORIX_CP_BIN, NORIX_AGENT_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15441}" CP_PORT="${CP_PORT:-18341}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
WORK="$(mktemp -d)" PG="norix-catalog-$$" CP_PID="" AGENT_PID="" PROJECT=""
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
cleanup() {
  local pid id
  for pid in $AGENT_PID $CP_PID; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  # The test removes the ones that end well.
  for id in $(sql "select replace(id::text, '-', '') from workloads union select replace(id::text, '-', '') from managed_databases" 2>/dev/null); do
    { docker ps -aq --filter "volume=norix-wv-${id:0:12}-data"; docker ps -aq --filter "name=${id:0:12}"; } | sort -u | xargs -r docker rm -fv >/dev/null 2>&1 || true
    docker volume ls -q --filter "name=${id:0:12}" | xargs -r docker volume rm >/dev/null 2>&1 || true
  done
  [[ -z "$PROJECT" ]] || docker network ls -q --filter "name=norix-p-${PROJECT//-/}" | xargs -r docker network rm >/dev/null 2>&1 || true
  docker rm -fv "$PG" >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
[[ -n "${NORIX_AGENT_BIN:-}" ]] || NORIX_AGENT_BIN="$(cd "$ROOT/agent" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1)"

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
for _ in $(seq 60); do sql 'select 1' >/dev/null 2>&1 && break; sleep 0.5; done
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null
SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
(cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_APPLY_WIREGUARD=0 \
  NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" "$NORIX_CP_BIN" >"$WORK/cp.log" 2>&1) &
CP_PID=$!
wait_http_ok "$NORIX_CP_URL/healthz" 60
NORIX_TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"CatalogSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$NORIX_TOKEN"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"smoke","ttlSeconds":3600}' | jq -r .token)"
NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=smoke NORIX_AGENT_WORKDIR="$WORK/agent" \
  NORIX_HEARTBEAT_SECS=2 "$NORIX_AGENT_BIN" >"$WORK/agent.log" 2>&1 &
AGENT_PID=$!
wait_nodes_online "$NORIX_TOKEN" 1 60 >/dev/null
PROJECT="$(rpc ProjectService/CreateProject '{"name":"catalog"}' | jq -r .project.id)"
if ! (cd "$ROOT/control-plane" && NORIX_TOKEN="$NORIX_TOKEN" NORIX_CATALOG_PROJECT="$PROJECT" \
  go test ./internal/apptemplates -run "TestEveryServiceComesBack/^(${SERVICES:-.*})\$" -parallel "${AT_ONCE:-2}" -count=1 -v -timeout 80m); then
  for name in cp agent; do echo "--- $name log" >&2; grep -aE 'WARN|ERROR' "$WORK/$name.log" | tail -30 >&2 || true; done
  exit 1
fi
