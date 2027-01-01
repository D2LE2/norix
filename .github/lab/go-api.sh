set -e -o pipefail
docker run -d --name pg -e POSTGRES_USER=norix -e POSTGRES_PASSWORD=x -e POSTGRES_DB=norix -p 5433:5432 postgres:16-alpine -c fsync=off -c max_connections=300
(cd terraform-provider-norix; go vet ./... ; go test ./...); cd control-plane; go vet ./... 
until docker exec pg psql -h 127.0.0.1 -U norix -c "create role norix_app login password 'x'"; do sleep 1; done
docker exec pg createdb -U norix norix_empty
export NORIX_TEST_DATABASE_URL="postgres://norix:x@127.0.0.1:5433/norix?sslmode=disable" NORIX_TEST_APP_DATABASE_URL="postgres://norix_app:x@127.0.0.1:5433/norix?sslmode=disable" NORIX_TEST_EMPTY_DATABASE_URL="postgres://norix:x@127.0.0.1:5433/norix_empty?sslmode=disable" NORIX_BUILD_SECRETS_KEY=$(openssl rand -hex 32)
go test -p 1 ./internal/db ./internal/api ./internal/notify -count=1 2>&1 | tail -80
