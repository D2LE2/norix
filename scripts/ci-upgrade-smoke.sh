#!/usr/bin/env bash
# Upgrade smoke N-1 → N (#313): runs the previous release, creates data with its API, then starts the
# current control plane on the same database and checks that everything is still there.
# Needs docker, jq, curl and openssl.
#
# Env: NORIX_UPGRADE_FROM  tag to upgrade from; by default, the newest published release
#      NORIX_CP_BIN        current control plane, built when unset
#      NORIX_CP_PREV_BIN   previous control plane, downloaded when unset
#      GITHUB_TOKEN        optional, for the limits of the GitHub API
set -euo pipefail

REPO="${NORIX_GITHUB_REPO:-D2LE2/norix}"
PG_PORT="${PG_PORT:-55435}"
CP_PORT="${CP_PORT:-18330}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../test/lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl; do
  command -v "$tool" >/dev/null || { echo "missing: $tool" >&2; exit 1; }
done
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "unsupported arch: $(uname -m)" >&2; exit 1 ;;
esac

WORK="$(mktemp -d)"
PG="norix-upgrade-pg-$$"
CP_PID=""
EMAIL=upgrade@norix.test
PASSWORD=UpgradeSmoke1!
log() { printf '[upgrade] %s\n' "$*"; }
fail() { echo "error: $*" >&2; exit 1; }
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
cleanup() {
  local code=$?
  kill $CP_PID 2>/dev/null || true
  [[ "$code" == 0 ]] || tail -n 25 "$WORK"/cp-*.log >&2 2>/dev/null || true
  docker rm -fv "$PG" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

PREV_TAG="${NORIX_UPGRADE_FROM:-}"
if [[ -z "$PREV_TAG" ]]; then
  auth=(); [[ -z "${GITHUB_TOKEN:-}" ]] || auth=(-H "Authorization: Bearer ${GITHUB_TOKEN}")
  # "latest" ignores pre-releases. The tag of this build, if there is one, is N.
  PREV_TAG="$(curl -fsSL --retry 5 --retry-all-errors "${auth[@]}" "https://api.github.com/repos/${REPO}/releases?per_page=20" \
    | jq -r --arg current "${GITHUB_REF_NAME:-}" \
      '[.[] | select(.draft == false and .tag_name != $current)] | sort_by(.published_at) | last | .tag_name')"
fi
[[ "$PREV_TAG" == v* ]] || fail "no previous release found: '${PREV_TAG}'"

PREV="${NORIX_CP_PREV_BIN:-$WORK/cp-prev}"
if [[ -z "${NORIX_CP_PREV_BIN:-}" ]]; then
  log "downloading ${PREV_TAG}"
  asset="norix-control-plane-linux-${ARCH}"
  base="https://github.com/${REPO}/releases/download/${PREV_TAG}"
  curl -fsSL --retry 5 --retry-all-errors -o "$PREV" "$base/$asset"
  curl -fsSL --retry 5 --retry-all-errors -o "$WORK/sums" "$base/SHA256SUMS"
  [[ "$(awk -v f="$asset" '$2 == f || $2 == "*" f {print $1}' "$WORK/sums")" == "$(sha256sum "$PREV" | cut -d' ' -f1)" ]] \
    || fail "checksum of ${asset}"
  chmod +x "$PREV"
fi
CURRENT="${NORIX_CP_BIN:-$WORK/cp-current}"
if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  log "building the current control plane"
  (cd "$ROOT/control-plane" && CGO_ENABLED=0 go build -buildvcs=false -o "$CURRENT" ./cmd/server)
fi

docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
for _ in $(seq 60); do sql 'select 1' >/dev/null 2>&1 && break; sleep 0.5; done
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'"

SECRETS_KEY="$(openssl rand -hex 32)"
start() { # start BIN NAME
  [[ -z "$CP_PID" ]] || { kill "$CP_PID"; wait "$CP_PID" 2>/dev/null || true; }
  # From an empty directory: the control plane reads the .env of the current one.
  mkdir -p "$WORK/run"
  (cd "$WORK/run" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none \
    NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
    "$1" >"$WORK/cp-$2.log" 2>&1) &
  CP_PID=$!
  wait_http_ok "$NORIX_CP_URL/healthz" 60 || fail "$2 does not start"
}
schema() { sql "SELECT version || ' ' || dirty FROM schema_migrations"; }
login() { norix_rpc_ok v1.AuthService/Login "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" | jq -r .token; }

start "$PREV" previous
log "running ${PREV_TAG}, schema $(schema)"
# bootstrapToken is unknown to releases before rc.1, which ignore it.
SESSION="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"upgrade\",\"adminName\":\"Upgrade\",\"adminEmail\":\"$EMAIL\",\"adminPassword\":\"$PASSWORD\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" \
  | jq -r .token)"
PROJECT="$(norix_rpc_ok v1.ProjectService/CreateProject '{"name":"marker"}' "$SESSION" | jq -r .project.id)"
WORKLOAD="$(norix_rpc_ok v1.WorkloadService/CreateWorkload "{\"workload\":{\"projectId\":\"$PROJECT\",\"name\":\"marker\",
  \"runtime\":1,\"imageOrSource\":\"nginx:alpine\",\"sourceKind\":\"image\",\"containerPort\":80,\"replicaCount\":1,
  \"envVars\":{\"MARKER\":\"kept\"}}}" "$SESSION" | jq -r .workload.id)"
[[ "$WORKLOAD" == *-* ]] || fail "${PREV_TAG} did not create the application"
BEFORE="$(schema)"

start "$CURRENT" current
AFTER="$(schema)"
log "running the current version, schema ${AFTER}"
[[ "$AFTER" == *" f"* ]] || fail "migration not finished: ${AFTER}"
(( ${AFTER% *} >= ${BEFORE% *} )) || fail "the schema went back: ${BEFORE} → ${AFTER}"
STATUS="$(curl -fsS "$NORIX_CP_URL/status")"
[[ "$(jq -r .status <<<"$STATUS")" == operational ]] || fail "status: ${STATUS}"
[[ "$(jq -r .version <<<"$STATUS")" == "$(cat "$ROOT/VERSION")" ]] || fail "/status does not report $(cat "$ROOT/VERSION"): ${STATUS}"
read_app() { norix_rpc_ok v1.WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" "$1" \
  | jq -r --arg id "$WORKLOAD" '.workloads[] | select(.id == $id) | "\(.name) \(.imageOrSource)"'; }
[[ "$(read_app "$SESSION")" == "marker nginx:alpine" ]] || fail "the session or the application was lost"
TOKEN="$(login)"
[[ -n "$TOKEN" && "$TOKEN" != null ]] || fail "the password stopped working"
# Values are encrypted: this also checks that the key still opens them.
VARS="$(norix_rpc_ok v1.WorkloadService/RevealWorkloadEnv "{\"workloadId\":\"$WORKLOAD\"}" "$TOKEN" | jq -c .envVars)"
[[ "$VARS" == '{"MARKER":"kept"}' ]] || fail "the variables were lost: ${VARS}"
# Not only reading: a write that uses the new columns.
norix_rpc_ok v1.ProjectService/CreateProject '{"name":"after"}' "$TOKEN" >/dev/null
log "OK: ${PREV_TAG} → $(cat "$ROOT/VERSION") (schema ${BEFORE% *} → ${AFTER% *}); session, password, application and variables kept"
