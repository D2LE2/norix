#!/usr/bin/env bash
# The old way, from a real Norix with a database. The captures of the website now come from web/scripts/site-shots.mjs,
# and the names of the files here are the ones of 1.0.0-rc.1.
# Needs Docker, Go, jq and web/node_modules (with the Chromium of Playwright): site/capture/shoot.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
TMP="$(mktemp -d)"; PG=norix-site-shots; PORT=18293; CP=''; ALIVE=''
trap '[[ -z "$ALIVE" ]] || kill "$ALIVE" 2>/dev/null; [[ -z "$CP" ]] || kill "$CP" 2>/dev/null; docker rm -f -v "$PG" >/dev/null 2>&1; git checkout -q -- control-plane/internal/webui; git clean -fdq control-plane/internal/webui; rm -rf "$TMP"' EXIT
sql() { docker exec -i "$PG" psql -h 127.0.0.1 -U norix -d norix -v ON_ERROR_STOP=1 -qAt "$@"; }

(cd web && bun run build >"$TMP/web.log")
rm -rf control-plane/internal/webui/dist && cp -r web/dist control-plane/internal/webui/dist
(cd control-plane && go build -o "$TMP/norix" ./cmd/server)

docker run -d --rm --name "$PG" -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=t -e POSTGRES_DB=norix -p 127.0.0.1:55293:5432 postgres:16-alpine >/dev/null
for _ in $(seq 60); do sql -c "CREATE ROLE norix_app LOGIN PASSWORD 't' NOINHERIT" 2>/dev/null && break; sleep 1; done
export MIGRATION_DATABASE_URL="postgres://norix:t@127.0.0.1:55293/norix?sslmode=disable" DATABASE_URL="postgres://norix_app:t@127.0.0.1:55293/norix?sslmode=disable"
export HTTP_ADDR="127.0.0.1:$PORT" NORIX_BUILD_SECRETS_KEY="$(openssl rand -hex 32)" NORIX_REGISTRY=none NORIX_APPLY_WIREGUARD=0 \
  NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$TMP/backups" NORIX_NODE_STALE_SECS=864000 NORIX_PUBLIC_URL="http://127.0.0.1:$PORT"
"$TMP/norix" -migrate-only >/dev/null 2>&1
"$TMP/norix" >"$TMP/norix.log" 2>&1 & CP=$!
for _ in $(seq 30); do curl -sf "http://127.0.0.1:$PORT/healthz" >/dev/null && break; sleep 1; done

rpc() { curl -sf -X POST "http://127.0.0.1:$PORT/api/v1.$1" -H 'Content-Type: application/json' ${TOKEN:+-H "Authorization: Bearer $TOKEN"} -d "$2"; }
BOOT="$(grep -o 'bootstrap_token=[0-9a-f]*' "$TMP/norix.log" | tail -1 | cut -d= -f2)"
TOKEN="$(rpc AuthService/CreateInitialAdmin "{\"organizationName\":\"Acme\",\"adminName\":\"Alex Rivera\",\"adminEmail\":\"alex@example.com\",\"adminPassword\":\"demo-Password-2026\",\"bootstrapToken\":\"$BOOT\"}" | jq -r .token)"
for p in shop blog internal-tools; do rpc ProjectService/CreateProject "{\"name\":\"$p\"}" >/dev/null; done
sed "s/__VERSION__/$(cat VERSION)/" site/capture/seed.sql | sql

# There are no agents: keep the servers and the apps as if they reported.
(while sleep 2; do sql >/dev/null 2>&1 <<'SQL'
UPDATE nodes SET last_seen_at=now()+interval '30 sec', status='online' WHERE NOT is_local;
UPDATE nodes SET name=name WHERE is_local;
DELETE FROM ops_alert_events;
UPDATE domain_routes SET status='active' WHERE status<>'active';
UPDATE managed_databases SET status='ready', last_error='' WHERE status<>'ready';
UPDATE workloads SET status='running', desired_action='none', last_error='', observed_generation=desired_generation WHERE name<>'status-page' AND status<>'running';
UPDATE workload_replicas r SET status='running', ready=true, desired_action='none', last_error='', observed_generation=r.desired_generation, container_id=encode(sha256(r.id::text::bytea),'hex') FROM workloads w WHERE w.id=r.workload_id AND w.name<>'status-page';
UPDATE deployments SET status='stopped' WHERE status IN ('pending','deploying') AND created_at<now()-interval '10 hours';
DELETE FROM metric_samples WHERE node_id IN (SELECT id FROM nodes WHERE is_local);
SQL
done) & ALIVE=$!
sleep 5

id() { sql -c "SELECT id FROM $1 ORDER BY created_at DESC LIMIT 1"; }
SHOP="$(id "projects WHERE name='shop'")"; APP="/projects/$SHOP/workloads/$(id "workloads WHERE name='storefront'")"; NODE="$(id "nodes WHERE name='fra-2'")"
cat >"$TMP/routes" <<R
login /login
overview /overview
projects /projects
project /projects/$SHOP
project-variables /projects/$SHOP/shared
new-resource /projects/$SHOP/new
new-application /projects/$SHOP/new/image
app-templates /app-templates
app $APP
app-deployments $APP/deployments
app-build-logs $APP/logs
app-configuration $APP/configuration
nodes /nodes
node /nodes/$NODE
domains /domains
domain /domains/$(id "domain_routes WHERE hostname='shop.example.com'")
databases /databases
database /databases/$(id "managed_databases WHERE name='shop_db'")
network /network
network-policy /network/policies/$(sql -c "SELECT id FROM workload_egress_policies WHERE mode='allowlist' LIMIT 1")
network-node /network/nodes/$NODE
observability /observability
sandboxes /sandboxes
sandbox /sandboxes/$(id sandboxes)
previews /previews
preview /previews/$(id "pr_previews WHERE pr_number=184")
wasm /wasm
ops /ops
access /access
team /teams/$(id "teams WHERE slug='storefront'")
settings-notifications /settings/notifications
R
cp site/capture/shoot.mjs web/zz-shoot.mjs
(cd web && node zz-shoot.mjs "http://127.0.0.1:$PORT" "$TMP/routes" "../site/assets/shots") || { rm -f web/zz-shoot.mjs; exit 1; }
rm -f web/zz-shoot.mjs
