#!/usr/bin/env bash
# Installs Norix with its real installer and opens the panel and an app on their domains, over
# HTTPS (#518). Certificates come from Pebble, a test authority that accepts any domain.
#
# It changes the machine (installs in /data/norix, uses ports 80, 443, 2019 and 8000), so it only
# runs in CI, or with NORIX_SMOKE_INSTALL=1 on a disposable machine. Needs root.
set -euo pipefail

[[ "${CI:-}" == true || "${NORIX_SMOKE_INSTALL:-0}" == 1 ]] || { echo "only for CI or a disposable machine" >&2; exit 2; }
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

# Some CI machines have a program of their own on port 443. Then all of it runs in a container
# that has its own Docker and its own network.
if [[ -z "${NORIX_SMOKE_INSIDE:-}" ]] && ss -Hlnt | grep -qE ':(80|443) '; then
  echo "[install-domains] ports 80 or 443 are in use here: running in a container"
  MACHINE="norix-smoke-machine-$$"
  trap 'docker rm -fv "$MACHINE" >/dev/null 2>&1 || true' EXIT
  docker run -d --privileged --name "$MACHINE" -v "$ROOT:/repo:ro" docker:29-dind >/dev/null
  docker exec "$MACHINE" apk add -q bash curl git grep iproute2 jq openssl tar
  for _ in $(seq 60); do docker exec "$MACHINE" docker info >/dev/null 2>&1 && break; sleep 1; done
  docker exec -e CI=true -e NORIX_SMOKE_INSIDE=1 "$MACHINE" bash /repo/test/smoke/install-domains.sh
  exit
fi
PANEL=panel.norix-smoke.dev
APP=app.norix-smoke.dev
LOCAL=app.norix-smoke.localhost
WORK="$(mktemp -d)"
export NORIX_CP_URL=http://127.0.0.1:8000
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"

log() { printf '[install-domains] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  for name in norix-control-plane-1 norix-agent-1 norix-edge-1; do
    echo "--- $name" >&2; docker logs --tail 40 "$name" >&2 2>&1 || true
  done
  exit 1
}
trap 'docker rm -f norix-pebble >/dev/null 2>&1 || true; rm -rf "$WORK"' EXIT
eventually() {
  local seconds="$1"; shift
  for _ in $(seq "$seconds"); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done
  fail "did not happen in ${seconds}s: $*"
}

docker run -d --name norix-pebble -p 127.0.0.1:14000:14000 -p 127.0.0.1:15000:15000 -e PEBBLE_VA_ALWAYS_VALID=1 \
  ghcr.io/letsencrypt/pebble:latest -config /test/config/pebble-config.json >/dev/null
docker cp norix-pebble:/test/certs/pebble.minica.pem "$WORK/pebble.pem"
# The proxy must trust the test authority from its first start.
docker volume create norix_norix_panel_caddy_data >/dev/null
docker run --rm -v norix_norix_panel_caddy_data:/data -v "$WORK:/from:ro" busybox cp /from/pebble.pem /data/pebble.pem
export NORIX_ACME_CA=https://127.0.0.1:14000/dir NORIX_EDGE_CA_FILE=/data/pebble.pem

# The installer clones a repository, so this is one with the files of this commit.
mkdir "$WORK/source"
git -c safe.directory='*' -C "$ROOT" archive HEAD | tar -x -C "$WORK/source"
git -C "$WORK/source" init -q -b smoke
git -C "$WORK/source" add -A
git -C "$WORK/source" -c user.name=smoke -c user.email=smoke@norix.test commit -qm smoke
log "installing"
NORIX_REPO="$WORK/source" NORIX_REF=smoke "$ROOT/scripts/get-norix.sh" --panel-domain "$PANEL" --acme-email smoke@norix-smoke.dev

eventually 60 curl -fsS -o /dev/null "https://127.0.0.1:15000/roots/0" -k
curl -fsSk https://127.0.0.1:15000/roots/0 >"$WORK/root.pem"
https() { curl -fsS --max-time 10 --cacert "$WORK/root.pem" --resolve "$1:443:127.0.0.1" "https://$1$2" "${@:3}"; }
eventually 90 https "$PANEL" /healthz
log "panel: HTTPS with a certificate of the authority"
location="$(curl -sS --resolve "$PANEL:80:127.0.0.1" -o /dev/null -w '%{redirect_url}' "http://$PANEL/login")"
[[ "$location" == "https://$PANEL/login" ]] || fail "plain HTTP goes to '$location'"
if ss -Hlnt | awk '{print $4}' | grep ':2019$' | grep -qvE '^(127\.0\.0\.1|\[::1\]):'; then fail "the admin API of Caddy is open"; fi

ENV_FILE=/data/norix/source/.env
SECRETS_KEY="$(grep '^NORIX_BUILD_SECRETS_KEY=' "$ENV_FILE" | cut -d= -f2)"
admin="{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"InstallSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}"
TOKEN="$(curl -fsS --cacert "$WORK/root.pem" --resolve "$PANEL:443:127.0.0.1" -H 'Content-Type: application/json' \
  -d "$admin" "https://$PANEL/api/v1.AuthService/CreateInitialAdmin" | jq -r .token)"
[[ -n "$TOKEN" && "$TOKEN" != null ]] || fail "could not create the first admin"
rpc() { norix_rpc_ok "v1.$1" "$2" "$TOKEN"; }
# The control plane is in the list too, but it does not run apps.
online() { rpc AgentService/ListNodes "{}" | jq -e 'any(.nodes[]?; .status == "online" and .capabilities.dockerSocket)'; }
eventually 90 online
PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
WORKLOAD="$(rpc WorkloadService/CreateWorkload "{\"workload\":{\"projectId\":\"$PROJECT\",\"name\":\"web\",\"imageOrSource\":\"nginx:alpine\",\"replicas\":1}}" | jq -r .workload.id)"
rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$WORKLOAD\"},\"containerPort\":80}" >/dev/null
for host in "$APP" "$LOCAL"; do
  rpc WorkloadService/AssignDomain "{\"workloadId\":\"$WORKLOAD\",\"hostname\":\"$host\"}" >/dev/null
done
serves() { "$@" | grep -q "Welcome to nginx"; }
eventually 120 serves https "$APP" /
log "app: HTTPS on a public domain"
eventually 60 serves curl -fsSk --resolve "$LOCAL:443:127.0.0.1" "https://$LOCAL/"
log "app: HTTPS on a local domain, with the internal certificate"
https "$PANEL" /healthz >/dev/null || fail "the routes of the apps removed the panel"

docker restart norix-edge-1 >/dev/null
eventually 60 serves https "$APP" /
eventually 20 https "$PANEL" /healthz
log "after restarting the proxy: OK"
# Without its configuration, the agent puts everything back.
docker stop norix-edge-1 >/dev/null
docker run --rm -v norix_norix_panel_caddy_config:/config busybox rm -rf /config/caddy
docker start norix-edge-1 >/dev/null
eventually 60 https "$PANEL" /healthz
eventually 20 serves https "$APP" /
log "after losing its configuration: OK"

# Updates without a failed request (#517): one every 0.1 s during three deploys in a row.
state() { rpc WorkloadService/ListWorkloads "{\"projectId\":\"$PROJECT\"}" | jq -r --arg id "$WORKLOAD" '.workloads[] | select(.id == $id) | "\(.status) \(.observedGeneration == .desiredGeneration) \(.hostPort)"'; }
settled() { [[ "$(state)" == "running true "* && "$(docker ps -q --filter "label=norix.workload_id=$WORKLOAD" | wc -l)" == 1 ]]; }
eventually 60 settled
(while [[ ! -e "$WORK/stop" ]]; do https "$APP" / -o /dev/null -w '%{http_code}\n' 2>/dev/null || echo failed; sleep 0.1; done) >"$WORK/codes" &
for update in 1 2 3; do
  before="$(state)"
  rpc WorkloadService/Deploy "{\"workload\":{\"id\":\"$WORKLOAD\"},\"containerPort\":80}" >/dev/null
  eventually 60 settled
  [[ "$(state)" != "$before" ]] || fail "update $update changed nothing: $before"
done
touch "$WORK/stop"; wait $!
[[ "$(sort -u "$WORK/codes" | paste -sd' ')" == 200 ]] || fail "requests during the updates: $(sort "$WORK/codes" | uniq -c | paste -sd' ')"
log "three updates, $(wc -l <"$WORK/codes") requests, none failed"

# Removing a domain closes only that one (#346).
domains() { rpc WorkloadService/ListDomains '{}' | jq -r '.routes[]? | "\(.hostname) \(.status) \(.id)"'; }
[[ "$(domains | grep -c ' active ')" == 2 ]] || fail "domains before removing one: $(domains)"
rpc WorkloadService/UnassignDomain "{\"id\":\"$(domains | awk -v host="$APP" '$1 == host { print $3 }')\"}" >/dev/null
removed() { ! domains | grep -q "^$APP " && ! https "$APP" /; }
eventually 60 removed
serves curl -fsSk --resolve "$LOCAL:443:127.0.0.1" "https://$LOCAL/" || fail "the other domain of the app closed too"
https "$PANEL" /healthz >/dev/null || fail "removing a domain closed the panel"
log "after removing a domain: only that one is closed"

# An app that stops without visits (#742). Here the agent is in a container, with its own limit of open files.
idle() {
  rpc WorkloadService/SetWorkloadIdle "{\"workloadId\":\"$WORKLOAD\",\"seconds\":$1}" >/dev/null
  eventually 90 settled
  eventually 30 serves curl -fsSk --resolve "$LOCAL:443:127.0.0.1" "https://$LOCAL/"
}
asleep() { [[ "$(state)" == asleep* && -z "$(docker ps -q --filter "label=norix.workload_id=$WORKLOAD")" ]]; }
idle 60
eventually 300 asleep
seq 100 | xargs -P 100 -I{} curl -fsSk -m 70 --resolve "$LOCAL:443:127.0.0.1" -o "$WORK/visit-{}" "https://$LOCAL/" || fail "a visit to an app that slept was lost"
[[ "$(cat "$WORK"/visit-* | grep -c 'Welcome to nginx!</h1>')" == 100 ]] || fail "not all the visits got the page"
idle 0
log "an app sleeps without visits, and 100 at once wake it up"

# A name of a person for a port of a sandbox (#437): the proxy asks the panel, and gets its certificate in the
# first visit. The sandbox itself is in test/smoke/sandboxes.sh.
SANDBOX=demo.norix-smoke.dev
docker exec -i norix-postgres-1 sh -c 'psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<SQL
WITH s AS (INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, tier, ports)
  SELECT p.organization_id, p.id, 'demo', 'blank', 'running', 3600, 1, 64, 'restricted', NOW() + INTERVAL '1 hour', (SELECT id FROM nodes ORDER BY created_at LIMIT 1), 'container',
    '[{"port": 8080, "access": "token", "token_hash": "00", "domain": "$SANDBOX"}]'
  FROM projects p WHERE p.id = '$PROJECT' RETURNING id, organization_id)
INSERT INTO sandbox_domains (hostname, organization_id, sandbox_id, port) SELECT '$SANDBOX', organization_id, id, 8080 FROM s;
SQL
answers() { [[ "$(curl -sS --max-time 20 --cacert "$WORK/root.pem" --resolve "$SANDBOX:443:127.0.0.1" -o /dev/null -w '%{http_code}' "https://$SANDBOX/")" == 401 ]]; }
eventually 60 answers
[[ "$(curl -sS --resolve "$SANDBOX:80:127.0.0.1" -o /dev/null -w '%{redirect_url}' "http://$SANDBOX/x")" == "https://$SANDBOX/x" ]] || fail "plain HTTP of a sandbox"
[[ "$(curl -sS --resolve "nobody.norix-smoke.dev:80:127.0.0.1" http://nobody.norix-smoke.dev/)" == "norix edge" ]] || fail "a name of nobody shows something else"
! curl -sS --max-time 10 --cacert "$WORK/root.pem" --resolve nobody.norix-smoke.dev:443:127.0.0.1 https://nobody.norix-smoke.dev/ >/dev/null 2>&1 || fail "a certificate for a name of nobody"
log "a name of a person for a sandbox: HTTPS"

# The panel makes its backups and has no access to Docker (#677).
docker inspect norix-control-plane-1 --format '{{json .Mounts}}' | grep -q docker.sock && fail "the panel has the Docker socket"
backup() {
  curl -fsS -X POST -H "Authorization: Bearer $TOKEN" "$NORIX_CP_URL/api/ops/backups" >"$WORK/backup.json" || return 1
  jq -e '[.. | objects | .Status? // empty] | index("completed")' "$WORK/backup.json"
}
backup >/dev/null || fail "backup of the panel: $(cat "$WORK/backup.json")"
log "backup of the panel: OK, without Docker"

# The server of the panel is lost, and only a downloaded backup and the settings file are left:
# docs/runbooks/DISASTER_RECOVERY.md with Docker (#480).
container="$(docker ps -q --filter "label=norix.workload_id=$WORKLOAD")"
curl -fsS -H "Authorization: Bearer $TOKEN" -o "$WORK/panel.sql" \
  "$NORIX_CP_URL/api/ops/backups/$(jq -r '[.. | objects | select(.Status? == "completed") | .ID][0]' "$WORK/backup.json")/download"
cp "$ENV_FILE" "$WORK/saved.env"
docker rm -fv norix-control-plane-1 norix-postgres-1 >/dev/null
docker volume rm norix_norix_postgres_data >/dev/null
rm -rf /data/norix/source
install -D -m 600 "$WORK/saved.env" "$ENV_FILE"
NORIX_REPO="$WORK/source" NORIX_REF=smoke "$ROOT/scripts/get-norix.sh"
docker stop norix-control-plane-1 >/dev/null
(cd /data/norix/source && docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml \
  run --rm -v "$WORK/panel.sql:/restore/panel.sql:ro" control-plane restore /restore/panel.sql)
docker start norix-control-plane-1 >/dev/null
eventually 60 https "$PANEL" /healthz
eventually 60 online
eventually 60 settled
[[ "$(docker ps -q --filter "label=norix.workload_id=$WORKLOAD")" == "$container" ]] || fail "the recovery started the app again"
log "new panel from a backup: the node is connected and the app was not restarted"

# Hosted mode on a server that already has an app: the panel says it, and does not delete it (#677).
container="$(docker ps -q --filter "label=norix.workload_id=$WORKLOAD")"
NORIX_REPO="$WORK/source" NORIX_REF=smoke "$ROOT/scripts/get-norix.sh" --hosted
[[ -z "$(docker ps -aq --filter name=norix-agent-1)" ]] || fail "hosted mode has an agent on the server of the panel"
eventually 60 https "$PANEL" /healthz
[[ "$(docker ps -q --filter "label=norix.workload_id=$WORKLOAD")" == "$container" ]] || fail "hosted mode touched an app"
warned() { docker logs norix-control-plane-1 2>&1 | grep -q "this server still has apps"; }
eventually 30 warned
refused() { ! rpc "$1" "$2" >"$WORK/refused" 2>&1 || fail "$1 was accepted in hosted mode"; }
refused SandboxService/CreateSandbox "{\"projectId\":\"$PROJECT\",\"name\":\"lab\"}"
refused WorkloadService/Deploy "{\"workload\":{\"id\":\"$WORKLOAD\"},\"containerPort\":80}"
backup >/dev/null || fail "backup in hosted mode: $(cat "$WORK/backup.json")"
log "hosted mode: no agent, HTTPS for the panel, the old app is still there and nothing new starts"
log OK
