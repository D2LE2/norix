set -e
(cd control-plane && go build -o /tmp/cp ./cmd/server); (cd agent && cargo build); (cd cli && cargo build)
export NORIX_CP_BIN=/tmp/cp NORIX_AGENT_BIN=$PWD/agent/target/debug/norix-agent NORIX_CLI_BIN=$PWD/cli/target/debug/norix
for t in log-drains external-secrets audit-export identity; do ./test/smoke/$t.sh >/tmp/$t.log 2>&1 && echo "$t ok" || { echo "$t FAILED"; tail -5 /tmp/$t.log; }; done
docker ps; sudo ss -ltnp
bad=0
for n in $(seq 12); do docker rmi -f caddy:2.8-alpine >/dev/null 2>&1 || true; echo "=== turn $n"; bash ./test/smoke/idle-first.sh || bad=$((bad+1)); done
echo "bad $bad"; [ $bad = 0 ]
