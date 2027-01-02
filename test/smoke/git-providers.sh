#!/usr/bin/env bash
# A connected account with a real Gitea: a private repository, deploys on push, previews and disconnecting (#327).
# GitHub and GitLab are simulated in the tests of Go: they need real accounts.
#
#   test/smoke/git-providers.sh
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN (built when unset)
set -euo pipefail

PG_PORT="${PG_PORT:-15439}" CP_PORT="${CP_PORT:-18326}" # and CP_PORT + 1 to + 3
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

WORK="$(mktemp -d)"
PG="norix-git-pg-$$" TEA="norix-git-gitea-$$" TLS="norix-git-tls-$$"
CP_PID="" AGENT_PID="" PROJECT=""

log() { printf '[git] %s\n' "$*"; }
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
fail() {
  echo "error: $*" >&2
  sql "select w.name, b.git_url, b.git_ref, b.status, b.last_error from builds b join workloads w on w.id = b.workload_id order by b.created_at" >&2 || true
  for name in cp agent; do echo "--- $name log" >&2; tail -20 "$WORK/$name.log" >&2 2>/dev/null || true; done
  docker logs --tail 20 "$TEA" >&2 2>&1 || true
  exit 1
}
cleanup() {
  local pid id
  for pid in $CP_PID $AGENT_PID; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  for id in $(sql 'select id from workloads' 2>/dev/null); do docker ps -aq --filter "label=norix.workload_id=$id" | xargs -r docker rm -fv >/dev/null; done
  for id in $(sql 'select id from compose_stacks' 2>/dev/null); do docker ps -aq --filter "label=norix.stack_id=$id" | xargs -r docker rm -fv >/dev/null; done
  for id in $(sql "select image from builds where image <> ''" 2>/dev/null); do docker rmi -f "$id" >/dev/null 2>&1 || true; done
  [[ -z "$PROJECT" ]] || docker network ls -q --filter "name=norix-p-${PROJECT//-/}" | xargs -r docker network rm >/dev/null 2>&1 || true
  docker rm -fv "$PG" "$TEA" "$TLS" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

if [[ -z "${NORIX_CP_BIN:-}" ]]; then
  NORIX_CP_BIN="$WORK/norix-control-plane"
  (cd "$ROOT/control-plane" && go build -o "$NORIX_CP_BIN" ./cmd/server)
fi
if [[ -z "${NORIX_AGENT_BIN:-}" ]]; then
  NORIX_AGENT_BIN="$(cd "$ROOT/agent" && cargo build --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1)"
fi

until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 120); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}

GATEWAY="$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}')"
docker run -d --name "$PG" -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=smoke \
  -p "127.0.0.1:${PG_PORT}:5432" postgres:16-alpine >/dev/null
TEA_URL="http://$GATEWAY:$((CP_PORT + 2))"
docker run -d --name "$TEA" -p "$GATEWAY:$((CP_PORT + 2)):3000" -p "$GATEWAY:$((CP_PORT + 3)):2222" \
  -e GITEA__server__ROOT_URL="$TEA_URL/" -e GITEA__server__SSH_DOMAIN="$GATEWAY" -e GITEA__server__SSH_PORT="$((CP_PORT + 3))" -e GITEA__security__INSTALL_LOCK=true -e GITEA__webhook__ALLOWED_HOST_LIST='*' \
  -e GITEA__webhook__SKIP_TLS_VERIFY=true -e GITEA__repository__DEFAULT_BRANCH=main gitea/gitea:1.25-rootless >/dev/null
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null

# The panel has HTTPS, as in a real server: Norix does not give its address to Gitea without it.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=panel" -keyout "$WORK/key.pem" -out "$WORK/cert.pem" 2>/dev/null
mkdir "$WORK/server"
SECRETS_KEY="$(openssl rand -hex 32)"
start_cp() {
  # From an empty directory: the control plane reads the .env of the current one.
  (cd "$WORK/server" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    HTTP_ADDR="0.0.0.0:${CP_PORT}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_APPLY_WIREGUARD=0 \
    NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_PUBLIC_URL="https://${GATEWAY}:$((CP_PORT + 1))" \
    NORIX_GIT_SSRF_ALLOWLIST="$1" "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1) &
  CP_PID=$!
  wait_http_ok "$NORIX_CP_URL/healthz" 60
}
start_cp ""
# TLS in front of the panel, on the network of Docker.
docker run -d --name "$TLS" --network host -v "$WORK:/w:ro" caddy:2-alpine sh -c \
  "printf '{\nadmin off\nauto_https off\n}\n:$((CP_PORT + 1)) {\ntls /w/cert.pem /w/key.pem\nreverse_proxy 127.0.0.1:${CP_PORT}\n}\n' > /tmp/Caddyfile && caddy run --config /tmp/Caddyfile" >/dev/null

TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"GitProviders1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
panel() { curl -sS --max-time 60 -X "$1" "$NORIX_CP_URL/api$2" -H "Authorization: Bearer $TOKEN" -d "${3:-}"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one NORIX_AGENT_WORKDIR="$WORK/agent" \
  NORIX_HEARTBEAT_SECS=1 NORIX_GIT_SSRF_ALLOWLIST="$GATEWAY" "$NORIX_AGENT_BIN" >"$WORK/agent.log" 2>&1 &
AGENT_PID=$!
until_is online sql "select status from nodes where name='one' and docker_socket"

# An account in that Gitea, with a private repository.
tea() { curl -sS --fail-with-body --max-time 20 -X "$1" "$TEA_URL/api/v1$2" -H "Authorization: token $KEY" -H 'Content-Type: application/json' -d "${3:-}"; }
tea_ready() { curl -sf "$TEA_URL/api/healthz" >/dev/null && echo ok; }
until_is ok tea_ready
docker exec "$TEA" gitea admin user create --username acme --password "$(openssl rand -hex 12)" --email acme@example.com --must-change-password=false >/dev/null
key() { docker exec "$TEA" gitea admin user generate-access-token --username "$1" --token-name "$2" --raw --scopes "$3" | tail -1; }
KEY="$(key acme person all)"
# What the guide asks for, and nothing else.
NORIX_KEY="$(key acme norix write:repository,write:issue,read:user)"
tea POST /user/repos '{"name":"web","private":true,"auto_init":true,"default_branch":"main"}' >/dev/null
# write BRANCH FILE TEXT [NEW_BRANCH]
write() { tea POST "/repos/acme/web/contents/$2" "$(jq -nc --arg b "$1" --arg t "$(printf '%s' "$3" | base64 -w0)" --arg n "${4:-}" '{branch:$b, content:$t, message:"change"} + (if $n == "" then {} else {new_branch:$n} end)')"; }
write main Dockerfile $'FROM scratch\nCOPY . /\n' >/dev/null
sleep 2 # Gitea looks for the webhooks of a push a moment later, and Norix must not have one yet.

account="$(jq -nc --arg a "$TEA_URL" --arg k "$NORIX_KEY" '{provider:"gitea", address:$a, key:$k}')"
[[ "$(panel POST /git/connections "$account")" == *"must start with https"* ]] || fail "a private address was accepted: $(panel POST /git/connections "$account")"
kill -9 "$CP_PID"; wait "$CP_PID" 2>/dev/null || true
start_cp "$GATEWAY"
connection="$(panel POST /git/connections "$account" | jq -r .id)" || fail "connect"
[[ "$connection" == *-* ]] || fail "connect: $(panel POST /git/connections "$account")"
found="$(panel GET "/git/connections/$connection/repositories" | jq -c '.repositories[] | select(.name == "acme/web" and .private)')"
repository="$(jq -r .id <<<"$found")"
[[ "$(panel GET "/git/connections/$connection/branches?repository=$repository" | jq -r '.branches[0]')" == main ]] || fail "branches"
log "a private Gitea works only when the one who runs the panel allows it"

PROJECT="$(rpc ProjectService/CreateProject '{"name":"git"}' | jq -r .project.id)"
APP="$(rpc WorkloadService/CreateWorkload "$(jq -nc --arg p "$PROJECT" --arg u "$(jq -r .clone_url <<<"$found")" '{workload:{projectId:$p, name:"web", runtime:"RUNTIME_TYPE_CONTAINER", sourceKind:"git",
  gitUrl:$u, gitRef:"main", dockerfilePath:"Dockerfile", containerPort:80, memoryLimitMb:64}}')" | jq -r .workload.id)"
linked="$(panel PUT "/apps/$APP/git" "{\"connection_id\":\"$connection\",\"repository_id\":$repository,\"on_push\":true,\"on_pull_request\":true}")"
[[ "$(jq -r .link.repository <<<"$linked")" == acme/web ]] || fail "link: $linked"
[[ "$(tea GET /repos/acme/web/keys | jq -c '[.[].read_only]')" == "[true]" ]] || fail "keys: $(tea GET /repos/acme/web/keys)"
builds() { sql "select string_agg(distinct b.status, ' ') || ' ' || count(*) from builds b where b.workload_id='$1'"; }
write main one hello >/dev/null
until_is "succeeded 1" builds "$APP"
write main ignored nothing other >/dev/null
sleep 2
until_is "succeeded 1" builds "$APP"
log "a push to its branch deploys the app, with a key that only reads this repository"

write main two hello feature >/dev/null
pull="$(tea POST /repos/acme/web/pulls '{"title":"change","head":"feature","base":"main"}' | jq -r .number)"
preview() { sql "select w.id from workloads w join environments e on e.id = w.environment_id where w.name like 'pr-$pull-%' and e.isolated and w.status <> 'deleting'"; }
for _ in $(seq 60); do [[ -n "$(preview)" ]] && break; sleep 0.5; done
until_is "succeeded 1" builds "$(preview)"
comments() { tea GET "/repos/acme/web/issues/$pull/comments" | jq -r '[.[].body | select(contains("Norix preview"))] | length'; }
until_is 1 comments
tea PATCH "/repos/acme/web/pulls/$pull" '{"state":"closed"}' >/dev/null
until_is "" preview
until_is 1 comments
log "a pull request has a preview and one comment, and it ends with it"

# Someone else copies the repository and opens a pull request.
docker exec "$TEA" gitea admin user create --username eve --password "$(openssl rand -hex 12)" --email eve@example.com --must-change-password=false >/dev/null
tea PUT /repos/acme/web/collaborators/eve '{"permission":"read"}' >/dev/null
OWNER_KEY="$KEY"
KEY="$(key eve person all)"
tea POST /repos/acme/web/forks '{}' >/dev/null
until_is eve/web sh -c "curl -s -H 'Authorization: token $KEY' $TEA_URL/api/v1/repos/eve/web | jq -r .full_name"
tea POST /repos/eve/web/contents/bad "$(jq -nc --arg t "$(printf bad | base64)" '{branch:"main", content:$t, message:"bad"}')" >/dev/null
tea POST /repos/acme/web/pulls '{"title":"from a fork","head":"eve:main","base":"main"}' >/dev/null
KEY="$OWNER_KEY"
sleep 3
[[ "$(sql 'select count(*) from pr_previews')" == 1 ]] || fail "a fork has a preview"
log "a pull request from a fork has no preview"

# A Compose app: what its services use, and the two ways of writing a limit in its file (#833).
tea POST /user/repos '{"name":"stack","auto_init":true,"default_branch":"main"}' >/dev/null
printf 'FROM alpine:3.20\nLABEL norix.managed_database_id=x norix.workload_id=x norix.replica_id=x\nCMD ["sleep", "3600"]\n' >"$WORK/Dockerfile"
compose_file='services:
  first: {build: ., mem_limit: 64m, stop_grace_period: 0s}
  second: {build: ., deploy: {resources: {limits: {memory: 96M}}}, stop_grace_period: 0s}
  third: {build: ., deploy: {replicas: 2}, stop_grace_period: 0s}
'
tea POST /repos/acme/stack/contents/Dockerfile "$(jq -nc --arg t "$(base64 -w0 <"$WORK/Dockerfile")" '{branch:"main", content:$t, message:"x"}')" >/dev/null
tea POST /repos/acme/stack/contents/compose.yml "$(jq -nc --arg t "$(printf '%s' "$compose_file" | base64 -w0)" '{branch:"main", content:$t, message:"x"}')" >/dev/null
ssh-keyscan -p "$((CP_PORT + 3))" "$GATEWAY" >>"$WORK/agent/known_hosts" 2>/dev/null
STACK="$(rpc WorkloadService/CreateComposeStack "$(jq -nc --arg p "$PROJECT" --arg u "ssh://git@$GATEWAY:$((CP_PORT + 3))/acme/stack.git" '{projectId:$p, name:"stack", gitUrl:$u, gitRef:"main", composePath:"compose.yml"}')" | jq -r .stack.id)"
tea POST /repos/acme/stack/keys "$(panel POST "/compose/$STACK/deploy-key" | jq -c '{title:"norix", read_only:true, key:.public_key}')" >/dev/null
rpc WorkloadService/ComposeStackAction "{\"id\":\"$STACK\",\"action\":\"redeploy\"}" >/dev/null
until_is running sql "select status from compose_stacks where id='$STACK'"
uses() { panel GET "/compose/$STACK/usage" | jq -c '[(.services // [])[] | {(.name): (.memory_limit / 1048576)}] | add'; }
until_is '{"first":64,"second":96,"third":0}' uses
panel GET "/compose/$STACK/usage" | jq -e '(.services | map(.memory) | add) == .now.memory and .now.memory > 0 and .now.memory_limit == 0 and .old_node == null' >/dev/null || fail "the app is not its services: $(panel GET "/compose/$STACK/usage" | jq -c '.now, .services')"
[[ "$(docker ps -q --filter "label=norix.stack_id=$STACK" --filter label=com.docker.compose.service=third | wc -l)" == 2 ]] || fail "the service does not have two containers"
rpc WorkloadService/ComposeStackAction "{\"id\":\"$STACK\",\"action\":\"delete\",\"purgeVolumes\":true}" >/dev/null
until_is 0 sql "select count(*) from compose_stacks"
log "a Compose app says what each service uses, and its limits are real"

[[ "$(panel DELETE "/git/connections/$connection")" == *'"clean":true'* ]] || fail "disconnect"
[[ "$(tea GET /repos/acme/web/keys)$(tea GET /repos/acme/web/hooks)" == "[][]" ]] || fail "something of Norix stays in the account"
write main three hello >/dev/null
sleep 2
until_is "succeeded 1" builds "$APP"
if grep -qF -e "$NORIX_KEY" -e "PRIVATE KEY" "$WORK"/*.log; then fail "a log has a key"; fi
log "OK disconnected: the app stays, and nothing deploys it alone"
