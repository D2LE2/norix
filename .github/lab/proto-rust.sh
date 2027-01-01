set -uo pipefail
export PATH=$PATH:$(go env GOPATH)/bin
buf lint && buf generate || exit 1
git add -A control-plane/internal/gen web/src/gen
echo '@@@PATCH'; git diff --cached --binary | gzip -9 | base64 -w 180; echo '@@@END'
bad=0
(cd agent && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test -- log_drain sandbox) 2>&1 | grep -v 'Compiling\|Downloa' | tail -60 || bad=1
(cd cli && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test) 2>&1 | grep -v 'Compiling\|Downloa' | tail -30 || bad=1
docker run -d --name pg -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=x -e POSTGRES_DB=norix -p 5433:5432 postgres:16-alpine -c fsync=off -c max_connections=300 >/dev/null
cd control-plane; go vet ./... || bad=1
until docker exec pg psql -h 127.0.0.1 -U norix -c "create role norix_app login password 'x'"; do sleep 1; done
docker exec pg createdb -U norix norix_empty
export NORIX_TEST_DATABASE_URL="postgres://norix:x@127.0.0.1:5433/norix?sslmode=disable" NORIX_TEST_APP_DATABASE_URL="postgres://norix_app:x@127.0.0.1:5433/norix?sslmode=disable" NORIX_TEST_EMPTY_DATABASE_URL="postgres://norix:x@127.0.0.1:5433/norix_empty?sslmode=disable" NORIX_BUILD_SECRETS_KEY=$(openssl rand -hex 32)
go test -p 1 ./internal/db ./internal/api -count=1 2>&1 | tail -50 || bad=1
exit $bad
