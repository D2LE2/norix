#!/usr/bin/env bash
# Multi-node E2E smoke (#37, #312): 3 agents, two replicas on two servers, drain one, kill the other,
# and both replicas end on the third.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
DIR="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

COMPOSE=(docker compose --env-file "$DIR/.env" -f "$DIR/docker-compose.yml")
export NORIX_CP_URL="${NORIX_CP_URL:-http://127.0.0.1:18080}"

ADMIN_EMAIL="${NORIX_MN_ADMIN_EMAIL:-mn-admin@norix.test}"
ADMIN_PASSWORD="${NORIX_MN_ADMIN_PASSWORD:-MultinodeSmoke1!}"
KEEP="${NORIX_MN_KEEP:-0}"

# stderr only — bootstrap_admin / helpers are captured with $() for tokens.
log() { printf '==> %s\n' "$*" >&2; }
sql() { "${COMPOSE[@]}" exec -T postgres psql -U norix -d norix -Atqc "$1"; }
replicas() { sql "select r.replica_index, n.name, r.status, r.container_id <> '' from workload_replicas r
  left join nodes n on n.id = r.assigned_node_id order by 1" | tr '\n' ' '; }
fail() {
  echo "error: $*" >&2
  echo "--- replicas: $(replicas 2>/dev/null)" >&2
  local name
  for name in control-plane agent-1 agent-2 agent-3; do
    echo "--- $name" >&2
    "${COMPOSE[@]}" logs --no-log-prefix --tail 200 "$name" 2>/dev/null | grep -v 'applying network plan' | tail -20 >&2 || true
  done
  exit 1
}
# until_sql WANT SECONDS QUERY WHAT
until_sql() {
  local got="" end=$((SECONDS + $2))
  while (( SECONDS < end )); do
    got="$(sql "$3" 2>/dev/null || true)"
    [[ "$got" == "$1" ]] && return 0
    sleep 2
  done
  fail "$4: got '${got}', want '$1'"
}

cleanup() {
  if [[ "$KEEP" == "1" ]]; then
    log "NORIX_MN_KEEP=1 — leaving stack up"
    return 0
  fi
  log "tearing down"
  # Only what belongs to this run: other Norix containers of this machine are not ours.
  local id
  for id in $(sql "select id from workloads" 2>/dev/null); do
    docker ps -aq --filter "label=norix.workload_id=$id" | xargs -r docker rm -fv >/dev/null || true
  done
  for id in $(sql "select id from projects" 2>/dev/null); do
    docker network rm "norix-p-${id//-/}" >/dev/null 2>&1 || true
  done
  "${COMPOSE[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT

ensure_bins() {
  mkdir -p "$DIR/bin"
  local cp_bin="$DIR/bin/norix-control-plane"
  local ag_bin="$DIR/bin/norix-agent"
  if [[ ! -x "$cp_bin" ]]; then
    log "building control-plane"
    mkdir -p "$ROOT/control-plane/internal/webui/dist"
    if [[ ! -f "$ROOT/control-plane/internal/webui/dist/index.html" ]]; then
      echo '<!doctype html><title>multinode</title>' >"$ROOT/control-plane/internal/webui/dist/index.html"
    fi
    (cd "$ROOT/control-plane" && CGO_ENABLED=0 go build -o "$cp_bin" ./cmd/server)
  fi
  if [[ ! -x "$ag_bin" ]]; then
    log "building agent (release)"
    (cd "$ROOT/agent" && cargo build --release -q)
    cp "$ROOT/agent/target/release/norix-agent" "$ag_bin"
  fi
  chmod +x "$cp_bin" "$ag_bin"
  # Absolute paths for compose bind mounts
  NORIX_CP_BIN="$(cd "$(dirname "$cp_bin")" && pwd)/$(basename "$cp_bin")"
  NORIX_AGENT_BIN="$(cd "$(dirname "$ag_bin")" && pwd)/$(basename "$ag_bin")"
  export NORIX_CP_BIN NORIX_AGENT_BIN
}

write_env() {
  if [[ ! -f "$DIR/.env" ]]; then
    cp "$DIR/.env.example" "$DIR/.env"
  fi
  # Refresh binary paths and secrets without wiping join tokens mid-run.
  local key
  key="$(grep -E '^NORIX_BUILD_SECRETS_KEY=' "$DIR/.env" | cut -d= -f2- || true)"
  if [[ -z "$key" ]]; then
    key="$(openssl rand -hex 32)"
  fi
  cat >"$DIR/.env" <<EOF
POSTGRES_DB=norix
POSTGRES_USER=norix
POSTGRES_PASSWORD=multinode-ci-postgres
POSTGRES_APP_PASSWORD=multinode-ci-app
DATABASE_URL=postgres://norix_app:multinode-ci-app@postgres:5432/norix?sslmode=disable
MIGRATION_DATABASE_URL=postgres://norix:multinode-ci-postgres@postgres:5432/norix?sslmode=disable
NORIX_HTTP_PORT=18080
NORIX_PUBLIC_URL=http://127.0.0.1:18080
NORIX_WEB_ORIGIN=http://127.0.0.1:18080
CORS_ALLOWED_ORIGINS=http://127.0.0.1:18080
NORIX_BUILD_SECRETS_KEY=${key}
NORIX_CP_BIN=${NORIX_CP_BIN}
NORIX_AGENT_BIN=${NORIX_AGENT_BIN}
AGENT1_JOIN_TOKEN=${AGENT1_JOIN_TOKEN:-}
AGENT2_JOIN_TOKEN=${AGENT2_JOIN_TOKEN:-}
AGENT3_JOIN_TOKEN=${AGENT3_JOIN_TOKEN:-}
EOF
}

bootstrap_admin() {
  local status token
  status="$(norix_rpc_ok "v1.AuthService/GetBootstrapStatus" "{}")"
  if [[ "$(echo "$status" | jq -r '.configured')" == "true" ]]; then
    log "already bootstrapped — logging in"
    token="$(norix_rpc_ok "v1.AuthService/Login" \
      "$(jq -nc --arg e "$ADMIN_EMAIL" --arg p "$ADMIN_PASSWORD" '{email:$e,password:$p}')" \
      | jq -r '.token')"
  else
    log "creating initial admin"
    local key
    key="$(grep -E '^NORIX_BUILD_SECRETS_KEY=' "$DIR/.env" | cut -d= -f2-)"
    token="$(norix_rpc_ok "v1.AuthService/CreateInitialAdmin" \
      "$(jq -nc --arg e "$ADMIN_EMAIL" --arg p "$ADMIN_PASSWORD" --arg t "$(norix_bootstrap_token "$key")" \
        '{organizationName:"multinode-lab",adminName:"MN Admin",adminEmail:$e,adminPassword:$p,bootstrapToken:$t}')" \
      | jq -r '.token')"
  fi
  [[ -n "$token" && "$token" != "null" ]] || fail "no session token"
  printf '%s' "$token"
}

create_join_token() {
  local session="$1"
  local name="$2"
  norix_rpc_ok "v1.AgentService/CreateJoinToken" \
    "$(jq -nc --arg n "$name" '{nodeName:$n,ttlSeconds:3600}')" \
    "$session" | jq -r '.token'
}

# --- main ---
command -v jq >/dev/null || fail "jq required"
command -v docker >/dev/null || fail "docker required"
command -v curl >/dev/null || fail "curl required"

ensure_bins
write_env
set -a
# shellcheck disable=SC1091
source "$DIR/.env"
set +a

log "starting postgres + control-plane"
"${COMPOSE[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
"${COMPOSE[@]}" up -d --build postgres control-plane
wait_http_ok "${NORIX_CP_URL}/healthz" 180
log "control-plane healthy"

SESSION="$(bootstrap_admin)"
log "creating join tokens"
AGENT1_JOIN_TOKEN="$(create_join_token "$SESSION" "agent-1")"
AGENT2_JOIN_TOKEN="$(create_join_token "$SESSION" "agent-2")"
AGENT3_JOIN_TOKEN="$(create_join_token "$SESSION" "agent-3")"
write_env
set -a
# shellcheck disable=SC1091
source "$DIR/.env"
set +a

log "starting 3 agents"
"${COMPOSE[@]}" up -d --build agent-1 agent-2 agent-3
# Wait until agent-1/2/3 are online by name — a stray node (e.g. leftover "control-plane")
# can satisfy count>=3 before the real agents finish enroll (#239).
wait_named_agents_online() {
  local token="$1"
  local timeout_s="${2:-180}"
  local i=0 resp missing
  while (( i < timeout_s )); do
    resp="$(norix_rpc_ok "v1.AgentService/ListNodes" "{}" "$token")" || true
    missing=""
    for want in agent-1 agent-2 agent-3; do
      id="$(echo "$resp" | jq -r --arg n "$want" '.nodes[]? | select(.name==$n and .status=="online") | .id' | head -1)"
      if [[ -z "$id" || "$id" == "null" ]]; then
        missing="${missing}${want} "
      fi
    done
    if [[ -z "$missing" ]]; then
      echo "$resp"
      return 0
    fi
    sleep 2
    i=$((i + 2))
  done
  echo "error: timed out waiting for agent-1/2/3 online (missing: ${missing}; got: $(echo "$resp" | jq -c '[.nodes[]? | {name,status}]'))" >&2
  return 1
}
if ! NODES_JSON="$(wait_named_agents_online "$SESSION" 180)"; then
  log "dumping agent containers (glibc mismatch / join token?)"
  for c in norix-mn-agent-1 norix-mn-agent-2 norix-mn-agent-3; do
    docker logs "$c" 2>&1 | tail -30 >&2 || true
  done
  fail "expected online nodes named agent-1, agent-2, agent-3"
fi
log "3 named agents online"
echo "$NODES_JSON" | jq -r '.nodes[] | "\(.name)\t\(.status)\t\(.id)"'

# mesh_ip AGENT: its address in the private network. reaches FROM TO: a ping through WireGuard.
mesh_ip() { sql "select split_part(wg_address, '/', 1) from nodes where name = '$1'"; }
reaches() { docker exec "norix-mn-$1" ping -c 1 -W 2 "$(mesh_ip "$2")" >/dev/null 2>&1; }
until_connected() {
  local from to end=$((SECONDS + 60))
  for from in agent-1 agent-2 agent-3; do
    for to in agent-1 agent-2 agent-3; do
      [[ "$from" == "$to" ]] && continue
      until reaches "$from" "$to"; do
        (( SECONDS < end )) || fail "$from does not reach $to: $(docker exec "norix-mn-$from" wg show 2>&1 | grep -v 'key')"
        sleep 1
      done
    done
  done
}
log "private network between the agents (#348)"
until_sql "3 3" 60 "select count(*) || ' ' || count(distinct wg_address) from nodes where name like 'agent-%' and network_status = 'ready'" "agents in the private network"
until_connected
[[ "$(docker exec norix-mn-agent-1 ip route get "$(mesh_ip agent-2)")" == *"dev wg-norix"* ]] || fail "the ping did not go through WireGuard"
# Every check-in brings the plan again: an equal one keeps the connection.
interface() { docker exec norix-mn-agent-1 cat /sys/class/net/wg-norix/ifindex; }
BEFORE="$(interface)"; sleep 12
[[ "$(interface)" == "$BEFORE" ]] || fail "the agent starts WireGuard again without a change"
log "rotate the key of agent-2"
key() { sql "select wg_public_key from nodes where name = 'agent-2'"; }
OLD_KEY="$(key)"
norix_rpc_ok "v1.AgentService/RotateNodeWireGuardKeys" \
  "$(jq -nc --arg id "$(sql "select id from nodes where name = 'agent-2'")" '{nodeId:$id}')" "$SESSION" >/dev/null
[[ "$(key)" != "$OLD_KEY" ]] || fail "the key did not change"
new_key_everywhere() {
  local agent new peers
  new="$(key)"
  for agent in agent-1 agent-3; do
    peers="$(docker exec "norix-mn-$agent" wg show wg-norix peers)" || return 1
    [[ "$peers" == *"$new"* && "$peers" != *"$OLD_KEY"* ]] || return 1
  done
}
for _ in $(seq 30); do new_key_everywhere && break; sleep 1; done
new_key_everywhere || fail "the other agents still have the old key"
until_connected
log "the three agents reach each other, also after the rotation"

log "create project + workload replica_count=2"
PROJ="$(norix_rpc_ok "v1.ProjectService/CreateProject" \
  '{"name":"mn-smoke"}' "$SESSION")"
PROJECT_ID="$(echo "$PROJ" | jq -r '.project.id')"
[[ -n "$PROJECT_ID" && "$PROJECT_ID" != "null" ]] || fail "no project id"

WL="$(norix_rpc_ok "v1.WorkloadService/CreateWorkload" \
  "$(jq -nc --arg pid "$PROJECT_ID" '{
    workload: {
      projectId: $pid,
      name: "mn-web",
      runtime: 1,
      imageOrSource: "nginx:alpine",
      sourceKind: "image",
      containerPort: 80,
      replicaCount: 2,
      scheduleStrategy: "spread"
    }
  }')" "$SESSION")"
WORKLOAD_ID="$(echo "$WL" | jq -r '.workload.id')"
[[ -n "$WORKLOAD_ID" && "$WORKLOAD_ID" != "null" ]] || fail "no workload id"
REPLICA_COUNT="$(echo "$WL" | jq -r '.workload.replicaCount')"
[[ "$REPLICA_COUNT" == "2" ]] || fail "expected replicaCount=2 got $REPLICA_COUNT"

log "deploy workload"
DEPLOY="$(norix_rpc_ok "v1.WorkloadService/Deploy" \
  "$(jq -nc --arg id "$WORKLOAD_ID" '{workload:{id:$id},containerPort:80}')" \
  "$SESSION")" || fail "Deploy"
log "Deploy ok: $(echo "$DEPLOY" | jq -c '{status,assignedNodeId,hostPort}')"
# The agents run in containers, so their probe cannot reach the port of the application: what counts
# here is the container, on two different servers.
CREATED="select count(*) || ' ' || count(distinct assigned_node_id) from workload_replicas where container_id <> ''"
until_sql "2 2" 120 "$CREATED" "two replicas on two servers"
log "two replicas on two servers: $(replicas)"

TARGET_ID="$(echo "$NODES_JSON" | jq -r '.nodes[] | select(.name=="agent-1") | .id' | head -1)"
[[ -n "$TARGET_ID" && "$TARGET_ID" != "null" ]] || TARGET_ID="$(echo "$NODES_JSON" | jq -r '.nodes[0].id')"

log "cordon node $TARGET_ID"
norix_rpc_ok "v1.AgentService/CordonNode" \
  "$(jq -nc --arg id "$TARGET_ID" '{nodeId:$id,cordoned:true}')" \
  "$SESSION" >/dev/null

log "drain node $TARGET_ID"
norix_rpc_ok "v1.AgentService/DrainNode" \
  "$(jq -nc --arg id "$TARGET_ID" '{nodeId:$id,draining:true}')" \
  "$SESSION" >/dev/null

CORDONED="$(norix_rpc_ok "v1.AgentService/ListNodes" "{}" "$SESSION" \
  | jq -r --arg id "$TARGET_ID" '.nodes[] | select(.id==$id) | "\(.cordoned) \(.draining)"')"
[[ "$CORDONED" == "true true" ]] || fail "expected cordoned+draining, got: $CORDONED"
log "cordon/drain asserted"

KILL_NAME="agent-2"
# Refresh list so we do not rely on a stale snapshot from enroll time.
NODES_JSON="$(norix_rpc_ok "v1.AgentService/ListNodes" "{}" "$SESSION")"
KILL_ID="$(echo "$NODES_JSON" | jq -r --arg n "$KILL_NAME" '.nodes[] | select(.name==$n) | .id' | head -1)"
[[ -n "$KILL_ID" && "$KILL_ID" != "null" ]] || fail "agent-2 node id missing (nodes=$(echo "$NODES_JSON" | jq -c '[.nodes[]? | {name,status,id}]'))"

log "killing agent container norix-mn-agent-2"
docker kill norix-mn-agent-2 >/dev/null
wait_node_status "$SESSION" "$KILL_ID" "offline" 120 >/dev/null
log "agent-2 is offline (heartbeat timeout)"

REMAINING="$(norix_rpc_ok "v1.AgentService/ListNodes" "{}" "$SESSION" \
  | jq '[.nodes[] | select(.status=="online")] | length')"
[[ "$REMAINING" -ge 2 ]] || fail "expected ≥2 online nodes after kill, got $REMAINING"
log "convergence check: $REMAINING nodes still online"

# agent-1 is drained and agent-2 is dead: only agent-3 is left.
until_sql "2 agent-3" 180 "select count(*) || ' ' || string_agg(distinct n.name, ',') from workload_replicas r
  join nodes n on n.id = r.assigned_node_id where r.container_id <> ''" "both replicas on agent-3"
log "both replicas moved to agent-3"

log "OK multinode smoke (#37)"
