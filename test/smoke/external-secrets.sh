#!/usr/bin/env bash
# The secrets of a team stay in its manager (#483): an app gets one from a real Vault and one from a server that
# works like AWS Secrets Manager. With Vault stopped, the app that uses it cannot be deployed and says why, its
# container goes on, and another app does not notice.
#
#   test/smoke/external-secrets.sh
#
# Runs a control plane and an agent on this host. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15442}"
CP_PORT="${CP_PORT:-18351}"
VAULT_PORT="${VAULT_PORT:-18352}"
AWS_PORT="${AWS_PORT:-18353}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
PG="norix-smoke-483-$$" VAULT="norix-smoke-483-vault-$$" AWS="norix-smoke-483-aws-$$"
CP_PID="" AGENT_PID="" PROJECT="" APPS=""

log() { printf '[secrets] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  for name in cp agent; do echo "--- $name log" >&2; tail -25 "$WORK/$name.log" >&2 || true; done
  exit 1
}
stop() { [[ -z "$1" ]] || { kill -9 "$1" 2>/dev/null || true; wait "$1" 2>/dev/null || true; }; }
cleanup() {
  local app
  stop "$AGENT_PID"; stop "$CP_PID"
  for app in $APPS; do docker ps -aq --filter "label=norix.workload_id=$app" | xargs -r docker rm -fv >/dev/null; done
  [[ -z "$PROJECT" ]] || docker network rm "norix-p-${PROJECT//-/}" >/dev/null 2>&1 || true
  docker rm -fv "$PG" "$VAULT" "$AWS" >/dev/null 2>&1 || true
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
docker run -d --name "$VAULT" --cap-add IPC_LOCK -e VAULT_DEV_ROOT_TOKEN_ID=root -e VAULT_ADDR=http://127.0.0.1:8200 -e VAULT_TOKEN=root \
  -p "127.0.0.1:${VAULT_PORT}:8200" hashicorp/vault:1.20 >/dev/null
docker run -d --name "$AWS" -p "127.0.0.1:${AWS_PORT}:5000" motoserver/moto:5.1.14 >/dev/null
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
wait_http_ok "http://127.0.0.1:$AWS_PORT/moto-api/" 60
vault() { docker exec -i "$VAULT" vault "$@"; }
vault secrets enable -path=kv -version=2 kv >/dev/null
vault kv put kv/app DB_PASSWORD=from-vault-1 >/dev/null
vault kv put kv/other DB_PASSWORD=not-for-norix >/dev/null
echo 'path "kv/data/app" { capabilities = ["read"] }' | vault policy write norix - >/dev/null
vault auth enable approle >/dev/null
vault write auth/approle/role/norix token_policies=norix token_ttl=1h >/dev/null
ROLE_ID="$(vault read -field=role_id auth/approle/role/norix/role-id)"
vault write -f -field=secret_id auth/approle/role/norix/secret-id >"$WORK/secret-id"
curl -sf "http://127.0.0.1:$AWS_PORT/" -H 'X-Amz-Target: secretsmanager.CreateSecret' -H 'Content-Type: application/x-amz-json-1.1' \
  -H 'Authorization: AWS4-HMAC-SHA256 Credential=test/20260101/eu-west-1/secretsmanager/aws4_request, SignedHeaders=host, Signature=x' \
  -d '{"Name":"prod/db","SecretString":"{\"password\":\"from-aws-1\"}"}' >/dev/null

SECRETS_KEY="$(openssl rand -hex 32)"
# From an empty directory: the control plane reads the .env of the current one.
start_panel() {
  (cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
  HTTP_ADDR="127.0.0.1:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none \
  NORIX_GIT_SSRF_ALLOWLIST=127.0.0.1 \
  NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
  "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1) &
  CP_PID=$!
  wait_http_ok "$NORIX_CP_URL/healthz" 60
}
start_panel
TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"ExternalSecrets1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
cli() { env NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$TOKEN" "$NORIX_CLI_BIN" "$@"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one \
  NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=1 "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
AGENT_PID=$!
until_is 1 sql "select count(*) from nodes where name='one' and status='online' and docker_socket"

printf 'aws-key-s3cret\n' >"$WORK/aws-key"
cli secrets vault --address "http://127.0.0.1:$VAULT_PORT" --role-id "$ROLE_ID" --secret-id "@$WORK/secret-id" >/dev/null
cli secrets aws --address "http://127.0.0.1:$AWS_PORT" --region eu-west-1 --access-key-id test --secret-access-key "@$WORK/aws-key" >/dev/null
cli secrets check vault kv/app --key DB_PASSWORD | grep -q 'can read it' || fail "the check of Vault"
cli secrets check aws prod/db --key password | grep -q 'can read it' || fail "the check of AWS"
answer="$(cli secrets check vault kv/app --key NONE 2>&1 || true)"; [[ "$answer" == *SECRET_NOT_FOUND* ]] || fail "one that does not exist: $answer"
answer="$(cli secrets check vault kv/other --key DB_PASSWORD 2>&1 || true)"; [[ "$answer" == *SECRET_DENIED* ]] || fail "one that it cannot read: $answer"

PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
app() { # name environment
  rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" --arg n "$1" --argjson e "$2" \
    '{workload:{projectId:$p, name:$n, imageOrSource:"nginx:alpine", runtime:"RUNTIME_TYPE_CONTAINER", memoryLimitMb:64, containerPort:80, envVars:$e}}')" | jq -r .workload.id
}
# shellcheck disable=SC2016
WEB="$(app web '{"DATABASE_URL":"postgres://app:${secret:vault:kv/app#DB_PASSWORD}@db","AWS_VALUE":"${secret:aws:prod/db#password}"}')"
PLAIN="$(app plain '{"A":"1"}')"
APPS="$WEB $PLAIN"
deploy() { rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$1\"},\"containerPort\":80}"; }
container() { docker ps -q --filter "label=norix.workload_id=$1"; }
variable() { docker exec "$(container "$WEB" | head -1)" printenv "$1"; }
deploy "$WEB" >/dev/null
until_is 'postgres://app:from-vault-1@db' variable DATABASE_URL
until_is from-aws-1 variable AWS_VALUE
log "the app has the secret of Vault and the one of AWS"

vault kv put kv/app DB_PASSWORD=from-vault-2 >/dev/null
[[ "$(cli secrets redeploy vault)" == web ]] || fail "the redeploy is not only of the app that uses it"
until_is 'postgres://app:from-vault-2@db' variable DATABASE_URL
until_is running sql "select status from workload_replicas where workload_id='$WEB'"
until_is 1 bash -c "docker ps -q --filter label=norix.workload_id=$WEB | wc -l"
log "after a rotation, a redeploy gives the new value"

docker stop -t 1 "$VAULT" >/dev/null
before="$(container "$WEB")"
answer="$(deploy "$WEB" 2>&1 || true)"
[[ "$answer" == *SECRET_STORE_DOWN* && "$answer" == *DATABASE_URL* && "$answer" != *kv/app* ]] || fail "a deploy without Vault: $answer"
start=$SECONDS
deploy "$PLAIN" >/dev/null
until_is running sql "select status from workload_replicas where workload_id='$PLAIN'"
((SECONDS - start < 30)) || fail "the app without secrets waited for Vault"
# The panel starts again and knows no value: what runs goes on.
stop "$CP_PID"; start_panel
sleep 8
[[ "$(container "$WEB")" == "$before" ]] || fail "the container of the app changed while Vault was down"
[[ "$(docker inspect -f '{{.RestartCount}} {{.State.Running}}' "$before")" == "0 true" ]] || fail "the app stopped"
log "without Vault: its app is not deployed and goes on, and the other one is deployed"

for value in from-vault-1 from-vault-2 from-aws-1 aws-key-s3cret "$(cat "$WORK/secret-id")"; do
  ! grep -qF "$value" "$WORK/cp.log" "$WORK/agent.log" || fail "a secret is in a log"
  [[ "$(docker exec "$PG" pg_dump -h 127.0.0.1 -U norix norix | grep -cF "$value")" == 0 ]] || fail "a secret is in the database of the panel"
done
log "no value is in the logs, the audit or the database"
answer="$(cli secrets delete vault 2>&1 || true)"; [[ "$answer" == *web* ]] || fail "it deleted a store that an app uses: $answer"
cli secrets delete vault --force >/dev/null
log OK
