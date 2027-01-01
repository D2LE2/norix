set -e
export PATH=$PATH:$(go env GOPATH)/bin
buf lint; buf generate
git add -A control-plane/internal/gen web/src/gen
echo '@@@PATCH'; git diff --cached --binary | gzip -9 | base64 -w 180; echo '@@@END'
