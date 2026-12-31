#!/usr/bin/env bash
# Apps without saved keys (#491): Norix signs a token for each one, and a real Vault checks it with the public
# keys of the panel. The token of an app of another project is refused, and Norix reads the secrets of an app
# with its own token.
#
#   test/smoke/identity.sh
#
# Runs a control plane and an agent on this host. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15444}"
CP_PORT="${CP_PORT:-18371}"
VAULT_PORT="${VAULT_PORT:-18372}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-491-$$" VAULT="norix-smoke-491-vault-$$"
CP_PID="" AGENT_PID="" PROJECTS="" APPS=""

log() { printf '[identity] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  for name in cp agent; do echo "--- $name log" >&2; tail -25 "$WORK/$name.log" >&2 || true; done
  exit 1
}
stop() { [[ -z "$1" ]] || { kill -9 "$1" 2>/dev/null || true; wait "$1" 2>/dev/null || true; }; }
cleanup() {
  local item
  stop "$AGENT_PID"; stop "$CP_PID"
  for item in $APPS; do docker ps -aq --filter "label=norix.workload_id=$item" | xargs -r docker rm -fv >/dev/null; done
  for item in $PROJECTS; do docker network rm "norix-p-${item//-/}" >/dev/null 2>&1 || true; done
  docker rm -fv "$PG" "$VAULT" >/dev/null 2>&1 || true
  rm -rf "$WORK" 2>/dev/null || true
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
built() { (cd "$ROOT/$1" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
[[ -n "${NORIX_AGENT_BIN:-}" ]] || NORIX_AGENT_BIN="$(built agent)"
[[ -n "${NORIX_CLI_BIN:-}" ]] || NORIX_CLI_BIN="$(built cli)"



docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
# In the network of the host: it has to read the keys of the panel.
docker run -d --name "$VAULT" --network host --cap-add IPC_LOCK -e VAULT_DEV_ROOT_TOKEN_ID=root -e "VAULT_DEV_LISTEN_ADDRESS=127.0.0.1:$VAULT_PORT" \
  -e "VAULT_ADDR=http://127.0.0.1:$VAULT_PORT" -e VAULT_TOKEN=root hashicorp/vault:1.20 >/dev/null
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
wait_http_ok "http://127.0.0.1:$VAULT_PORT/v1/sys/health" 60
vault() { docker exec -i "$VAULT" vault "$@"; }

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
start_panel() {
  (cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_PUBLIC_URL=https://panel.example.test \
  NORIX_GIT_SSRF_ALLOWLIST=127.0.0.1 \
  NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
  "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1) &
  CP_PID=$!
  wait_http_ok "$NORIX_CP_URL/healthz" 60
}
start_panel
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"WorkloadIdentity1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
cli() { env NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one \
  NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
AGENT_PID=$!
until_is 1 sql "select count(*) from nodes where name='one' and status='online' and docker_socket"
ORG="$(sql 'select id from organizations')"
[[ "$(curl -s -o /dev/null -w '%{http_code}' "$NORIX_CP_URL/oidc/$ORG/jwks")" == 404 ]] || fail "there are keys that nobody asked for"

project() { rpc ProjectService/CreateProject "{\"name\":\"$1\"}" | jq -r .project.id; }
app() { # project name environment
  rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$1" --arg n "$2" --argjson e "$3" \
    '{workload:{projectId:$p, name:$n, imageOrSource:"nginx:alpine", runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:64, containerPort:80, envVars:$e}}')" | jq -r .workload.id
}
deploy() { rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$1\"},\"containerPort\":80}" >/dev/null; }
inside() { local id="$1"; shift; docker exec "$(docker ps -q --filter "label=norix.workload_id=$id" | head -1)" "$@"; }
SHOP="$(project shop)" OTHER="$(project other)"
PROJECTS="$SHOP $OTHER"
WEB="$(app "$SHOP" web '{}')" STRANGER="$(app "$OTHER" stranger '{}')"
# shellcheck disable=SC2016
READER="$(app "$SHOP" reader '{"VALUE":"${secret:vault:kv/app#VALUE}"}')"
APPS="$WEB $STRANGER $READER"
SUBJECT="$(cli --output json identity on --workload-id "$WEB" --audience vault | jq -r .identity.subject)"
cli identity on --workload-id "$STRANGER" --audience vault >/dev/null
ISSUER="$(curl -sf "$NORIX_CP_URL/oidc/$ORG/.well-known/openid-configuration" | jq -r .issuer)"
[[ "$ISSUER" == "https://panel.example.test/oidc/$ORG" ]] || fail "issuer: $ISSUER"

vault secrets enable -path=kv -version=2 kv >/dev/null
vault kv put kv/app VALUE=from-vault >/dev/null
echo 'path "kv/data/app" { capabilities = ["read"] }' | vault policy write read-app - >/dev/null
vault auth enable jwt >/dev/null
vault write auth/jwt/config jwks_url="$NORIX_CP_URL/oidc/$ORG/jwks" bound_issuer="$ISSUER" >/dev/null
role() { vault write "auth/jwt/role/$1" role_type=jwt user_claim=sub bound_audiences=vault bound_subject="$2" token_policies=read-app >/dev/null; }
role web "$SUBJECT"
role norix "org/$ORG/secret-store/vault"

deploy "$WEB"; deploy "$STRANGER"
# A deploy keeps the old container until the new one is ready: wait for only the new one.
version() { docker ps --filter "label=norix.workload_id=$1" --format '{{.Label "norix.generation"}}'; }
for item in $WEB $STRANGER; do until_is "$(sql "select desired_generation from workloads where id='$item'")" version "$item"; done
until_is 0 bash -c "docker exec \$(docker ps -q --filter label=norix.workload_id=$WEB) test -s /var/run/norix/identity/token; echo \$?"
until_is 0 bash -c "docker exec \$(docker ps -q --filter label=norix.workload_id=$STRANGER) test -s /var/run/norix/identity/token; echo \$?"
[[ "$(inside "$WEB" printenv NORIX_IDENTITY_TOKEN_FILE)" == /var/run/norix/identity/token ]] || fail "the app does not know where its token is"
token() { docker exec -u 1000 "$(docker ps -q --filter "label=norix.workload_id=$1")" cat /var/run/norix/identity/token; }
login() { curl -s "http://127.0.0.1:$VAULT_PORT/v1/auth/jwt/login" -d "{\"role\":\"web\",\"jwt\":\"$1\"}"; }
KEY="$(login "$(token "$WEB")" | jq -r .auth.client_token)"
[[ "$(curl -s -H "X-Vault-Token: $KEY" "http://127.0.0.1:$VAULT_PORT/v1/kv/data/app" | jq -r .data.data.VALUE)" == from-vault ]] || fail "Vault does not accept the token of the app: $(login "$(token "$WEB")")"
[[ "$(login "$(token "$STRANGER")")" == *"invalid subject"* ]] || fail "Vault accepts an app of another project: $(login "$(token "$STRANGER")")"
! inside "$WEB" sh -c 'echo x >/var/run/norix/identity/token' 2>/dev/null || fail "an app changed its token"
log "a real Vault accepts the token of the app, and not the one of another project"

cli secrets vault --address "http://127.0.0.1:$VAULT_PORT" --jwt-role norix >/dev/null
deploy "$READER"
until_is from-vault inside "$READER" printenv VALUE
log "Norix reads a secret of Vault without a saved key"

# It gets old, and changes without a deploy.
before="$(token "$WEB")" container="$(docker ps -q --filter "label=norix.workload_id=$WEB")"
touch -d '-20 min' "$WORK/agent/identity/$WEB/token"
for _ in $(seq 100); do [[ "$(token "$WEB")" == "$before" ]] || break; sleep 1; done
[[ "$(token "$WEB")" != "$before" && "$(docker ps -q --filter "label=norix.workload_id=$WEB")" == "$container" ]] || fail "the token did not change"
login "$(token "$WEB")" | jq -e .auth.client_token >/dev/null || fail "the new token is not good"
log "the token changes while the app runs"

cli identity rotate --yes >/dev/null
sleep 1
# Vault reads the keys again when it does not know the one of a token.
touch -d '-20 min' "$WORK/agent/identity/$WEB/token"
before="$(token "$WEB")"
for _ in $(seq 100); do [[ "$(token "$WEB")" == "$before" ]] || break; sleep 1; done
login "$(token "$WEB")" | jq -e .auth.client_token >/dev/null || fail "after new keys, the new token is not good"
[[ "$(curl -sf "$NORIX_CP_URL/oidc/$ORG/jwks" | jq '.keys | length')" == 1 ]] || fail "the old key is still there"
rpc WorkloadService/DeleteWorkload "{\"id\":\"$STRANGER\"}" >/dev/null
touch -d '-20 min' "$WORK/agent/identity/$STRANGER/token"
until_is gone bash -c "[[ -e '$WORK/agent/identity/$STRANGER' ]] && echo there || echo gone"
! grep -qE 'eyJ[A-Za-z0-9_-]{20}' "$WORK/cp.log" "$WORK/agent.log" || fail "a token is in a log"
log "new keys, and nothing is left of an app that was deleted"
log OK
