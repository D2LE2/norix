# The laboratory of docs/runbooks/STAGE0_RC1_CHECKLIST.md
set -uo pipefail
docker run -d --name pg -e POSTGRES_DB=norix -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=dbsecret123 -p 127.0.0.1:15999:5432 postgres:16-alpine >/dev/null
sql() { docker exec pg psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
until sql 'select 1' >/dev/null 2>&1; do sleep 1; done
sql "CREATE ROLE norix_app LOGIN PASSWORD 'appsecret123'"
(cd control-plane && CGO_ENABLED=0 go build -o /tmp/cp ./cmd/server)
KEY=$(openssl rand -hex 32); mkdir -p /tmp/w; cd /tmp/w
env DATABASE_URL="postgres://norix_app:appsecret123@127.0.0.1:15999/norix?sslmode=disable" MIGRATION_DATABASE_URL="postgres://norix:dbsecret123@127.0.0.1:15999/norix?sslmode=disable" HTTP_ADDR=0.0.0.0:18999 NORIX_BUILD_SECRETS_KEY=$KEY NORIX_REGISTRY=none NORIX_APPLY_WIREGUARD=0 /tmp/cp >/tmp/cp.log 2>&1 &
for _ in $(seq 60); do curl -fsS 127.0.0.1:18999/healthz >/dev/null 2>&1 && break; sleep 1; done
ip=$(hostname -I | cut -d' ' -f1)
ask() { curl -s -o /tmp/out -w '%{http_code}' -X POST -H 'Content-Type: application/json' -H 'Connect-Protocol-Version: 1' ${TOK:+-H "Authorization: Bearer $TOK"} --data "$3" "http://$1:18999/api/v1.$2"; echo " $(head -c 160 /tmp/out | sed 's/"token":"[^"]*"/"token":"…"/')"; }
BT=$(sed -n 's/.*bootstrap_token=\([0-9a-f]*\).*/\1/p' /tmp/cp.log | head -1); PW='Str0ng-Passw0rd-991'
new() { echo "{\"adminEmail\":\"a@b.test\",\"adminName\":\"A\",\"adminPassword\":\"$PW\",\"organizationName\":\"o\",\"bootstrapToken\":\"$1\"}"; }
echo "@@ S0-BOOT"; ask 127.0.0.1 AuthService/CreateInitialAdmin "$(new '')"; ask $ip AuthService/CreateInitialAdmin "$(new '')"; ask $ip AuthService/CreateInitialAdmin "$(new $BT)"; ask 127.0.0.1 AuthService/CreateInitialAdmin "$(new $BT)"
TOK=$(jq -r .token /tmp/out)
echo "@@ S0-RLS"; sql "select count(*) from pg_class where relforcerowsecurity"; sql "select rolname,rolsuper,rolbypassrls from pg_roles where rolname in ('norix_app','norix_system')"
ask 127.0.0.1 ProjectService/CreateProject '{"name":"shop"}'; docker exec -e PGPASSWORD=appsecret123 pg psql -h 127.0.0.1 -U norix_app -d norix -Atqc 'select count(*) from projects'; sql 'select count(*) from projects'
echo "@@ S0-SSRF"; P=$(sql 'select id from projects limit 1'); for u in http://127.0.0.1/x http://169.254.169.254/x http://10.0.0.1/x https://127.0.0.1/x https://169.254.169.254/x https://10.0.0.1/x; do ask 127.0.0.1 ProjectService/UpsertNotificationChannel "{\"projectId\":\"$P\",\"name\":\"n\",\"kind\":\"webhook\",\"target\":\"$u\",\"events\":[\"deploy.failed\"],\"enabled\":true}"; done
echo "@@ S0-CORS"; curl -si -H 'Origin: https://evil.example' 127.0.0.1:18999/healthz | grep -ci access-control-allow-origin; curl -si -X OPTIONS -H 'Origin: https://evil.example' -H 'Access-Control-Request-Method: POST' 127.0.0.1:18999/api/v1.ProjectService/ListProjects | grep -ci access-control-allow-origin
echo "@@ S0-METRICS"; curl -s -o /dev/null -w '%{http_code}\n' 127.0.0.1:18999/metrics
echo "@@ S0-AUTH"; TOK=; for n in 1 2 3 4 5 6 7; do ask 127.0.0.1 AuthService/Login '{"email":"a@b.test","password":"wrong-Wr0ng-77"}'; done
echo "@@ S0-LOG"; for x in "$PW" dbsecret123 appsecret123 wrong-Wr0ng-77 "$KEY"; do grep -cF -- "$x" /tmp/cp.log; done
echo "@@ S0-SOCK"; cd "$GITHUB_WORKSPACE/deploy/norix"; (cat .env.example 2>/dev/null; printf 'POSTGRES_PASSWORD=x\nNORIX_APP_DB_PASSWORD=x\nNORIX_BUILD_SECRETS_KEY=x\nNORIX_JOIN_TOKEN=x\n') >/tmp/env; docker compose --env-file /tmp/env -f docker-compose.prod.yml config --format json 2>/tmp/err | jq -r '.services|to_entries[]|select((.value.volumes//[])|any((.source//"")|test("docker.sock")))|.key'; tail -3 /tmp/err
cd "$GITHUB_WORKSPACE/control-plane"
echo "@@ unit"; go test ./internal/api -run 'TestLoginAttempts|TestAuthAttempts|TestRateLimiter|TestPushWebhook|TestGitHubWebhook|TestWithCORS' -count=1 -v 2>&1 | grep -E '^(---|ok|FAIL)'; go test ./internal/gitssrf -count=1
exit 0
