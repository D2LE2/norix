#!/usr/bin/env bash
# Upgrade smoke N-1 → N (#313): runs the previous release, creates data with its API, then starts the
# current control plane on the same database and checks that everything is still there.
# Needs docker, jq, curl and openssl.
#
# Env: NORIX_UPGRADE_FROM  tag to upgrade from; by default, the newest published release
#      NORIX_CP_BIN        current control plane, built when unset
#      NORIX_AGENT_BIN     current agent, built when unset
#      GITHUB_TOKEN        optional, for the limits of the GitHub API
set -euo pipefail

REPO="${NORIX_GITHUB_REPO:-D2LE2/norix}"
PG_PORT="${PG_PORT:-15435}"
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
AGENT_PID=""
EMAIL=upgrade@norix.test
PASSWORD=UpgradeSmoke1!
log() { printf '[upgrade] %s\n' "$*"; }
fail() { echo "error: $*" >&2; exit 1; }
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
cleanup() {
  local code=$?
  kill $CP_PID $AGENT_PID 2>/dev/null || true
  [[ "$code" == 0 ]] || tail -n 25 "$WORK"/cp-*.log "$WORK"/agent-*.log >&2 2>/dev/null || true
  # shellcheck disable=SC2046
  docker rm -fv $(ours; app) >/dev/null 2>&1 || true
  docker rm -fv "$PG" >/dev/null 2>&1 || true
  umount "$WORK"/agent/sandbox-volumes/*/files 2>/dev/null || true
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

log "downloading ${PREV_TAG}"
base="https://github.com/${REPO}/releases/download/${PREV_TAG}"
curl -fsSL --retry 5 --retry-all-errors -o "$WORK/sums" "$base/SHA256SUMS"
published() { # published NAME FILE
  curl -fsSL --retry 5 --retry-all-errors -o "$2" "$base/$1-linux-${ARCH}"
  [[ "$(awk -v f="$1-linux-${ARCH}" '$2 == f || $2 == "*" f {print $1}' "$WORK/sums")" == "$(sha256sum "$2" | cut -d' ' -f1)" ]] || fail "checksum of $1"
  chmod +x "$2"
}
PREV="$WORK/cp-prev"
published norix-control-plane "$PREV"
published norix-agent "$WORK/agent-prev"
CURRENT="${NORIX_CP_BIN:-$WORK/cp-current}"
if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  log "building the current control plane"
  (cd "$ROOT/control-plane" && CGO_ENABLED=0 go build -buildvcs=false -o "$CURRENT" ./cmd/server)
fi

AGENT="${NORIX_AGENT_BIN:-$WORK/agent-current}"
if [[ -z "${NORIX_AGENT_BIN:-}" ]]; then
  log "building the current agent"
  (cd "$ROOT/agent" && cargo build -q) && cp "$ROOT/agent/target/debug/norix-agent" "$AGENT"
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
start_agent() { # start_agent BIN NAME
  [[ -z "$AGENT_PID" ]] || { kill "$AGENT_PID"; wait "$AGENT_PID" 2>/dev/null || true; }
  env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="${JOIN:-}" NORIX_NODE_NAME=one NORIX_AGENT_WORKDIR="$WORK/agent" \
    NORIX_HEARTBEAT_SECS=2 NORIX_APPLY_WIREGUARD=0 "$1" >"$WORK/agent-$2.log" 2>&1 &
  AGENT_PID=$!
}
until_is() { # until_is WANTED COMMAND…
  local wanted="$1" got=""; shift
  for _ in $(seq 120); do got="$("$@" 2>/dev/null || true)"; [[ "$got" == "$wanted" ]] && return; sleep 0.5; done
  fail "expected '$wanted' and got '$got': $*"
}
online() { sql "SELECT count(*) FROM nodes WHERE name = 'one' AND status = 'online' AND last_seen_at > now() - interval '6 seconds'"; }
app() { docker ps -aq --filter "label=norix.project_id=${PROJECT:-none}"; }
started() { docker inspect -f "{{.Id}} {{.State.StartedAt}} {{.State.Running}}" "$(app)"; }
ours() { docker ps -aq --filter "name=norix-sandbox-"; }
sandbox() { norix_rpc_ok "v1.SandboxService/$1" "$2" "$SESSION"; }
create_sandbox() { sandbox CreateSandbox "{\"projectId\":\"$PROJECT\",\"name\":\"$1\",\"memoryMb\":128${2:-}}" | jq -r .sandbox.id; }
inside() { sandbox ExecSandbox "$(jq -nc --arg id "$1" --arg c "$2" '{id:$id, command:["sh","-c",$c]}')" | jq -r .output | tail -n +3; }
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
# A server that an agent already looks after, and sandboxes that are alive (#473).
JOIN="$(norix_rpc_ok v1.AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' "$SESSION" | jq -r .token)"
start_agent "$WORK/agent-prev" previous
until_is 1 online
until_is true sh -c "docker inspect -f '{{.State.Running}}' \$(docker ps -aq --filter label=norix.project_id=$PROJECT)"
APP="$(started)"
STAYS="$(create_sandbox stays)"
SHORT="$(create_sandbox short ',"ttlSeconds":15')"
inside "$STAYS" 'echo kept >/root/file' >/dev/null
[[ "$(ours | wc -l)" -ge 2 ]] || fail "${PREV_TAG} did not create the sandboxes"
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

# The panel is new and the agent is not: the order of docs/UPGRADE.md.
until_is 1 online
[[ "$(inside "$STAYS" 'cat /root/file')" == kept ]] || fail "a sandbox lost its files"
until_is "" docker ps -aq --filter "name=norix-sandbox-$SHORT"
[[ "$(sql "SELECT count(*) FROM sandboxes WHERE state NOT IN ('creating','running','paused','pausing','stopping','stopped','failed','expired','deleted')")" == 0 ]] || fail "a sandbox has an unknown state"
CODE="$(norix_rpc v1.SandboxService/CreateSandbox "{\"projectId\":\"$PROJECT\",\"name\":\"strong\",\"isolation\":\"require-gvisor\"}" "$SESSION" || true)"
[[ "$CODE" == *failed_precondition* && "$CODE" == *node* ]] || fail "an agent of ${PREV_TAG} cannot have this sandbox, and the panel does not say it: $CODE"
[[ "$(started)" == "$APP" ]] || fail "the application started again: $APP → $(started)"
log "with the new panel and the agent of ${PREV_TAG}: the node is online, and the sandboxes work"

start_agent "$AGENT" current
until_is container sql "SELECT sandbox_tiers[1] FROM nodes WHERE name = 'one'"
[[ "$(inside "$STAYS" 'cat /root/file')" == kept ]] || fail "a sandbox lost its files after the agent changed"
sandbox CreateSandboxVolume "{\"projectId\":\"$PROJECT\",\"name\":\"data\",\"sizeMb\":64}" >/dev/null
NEW="$(create_sandbox new ',"volumes":[{"volume":"data","path":"/data"}]')"
[[ -n "$(sql "SELECT node_id FROM sandboxes WHERE id = '$NEW'")" ]] || fail "the new sandbox is not on the node"
inside "$NEW" 'echo kept >/root/file; echo kept >/data/file; sync' >/dev/null
COPY="$(sandbox SnapshotSandbox "{\"id\":\"$NEW\",\"name\":\"copy\"}" | jq -r .snapshot.id)"

# The same version again, as when somebody repeats the update: everything that is alive stays.
start "$CURRENT" again
start_agent "$AGENT" again
until_is kept inside "$NEW" 'cat /root/file'
[[ "$(inside "$NEW" 'cat /data/file')" == kept ]] || fail "a volume lost its files"
FROM="$(create_sandbox from ",\"snapshotId\":\"$COPY\"")"
[[ "$(inside "$FROM" 'cat /root/file')" == kept ]] || fail "a copy lost its files"
for id in "$STAYS" "$NEW" "$FROM"; do sandbox DestroySandbox "{\"id\":\"$id\"}" >/dev/null; done
until_is "" ours
[[ "$(started)" == "$APP" ]] || fail "the application started again: $APP → $(started)"
log "with the new agent: the application never stopped, the sandbox of before, a new one with a volume and a copy; nothing is left in the server"
log "OK: ${PREV_TAG} → $(cat "$ROOT/VERSION") (schema ${BEFORE% *} → ${AFTER% *}); session, password, application and variables kept"
