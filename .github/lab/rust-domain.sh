set -uo pipefail
built() { (cd "$1" && cargo build --release --message-format=json-render-diagnostics | jq -r 'select(.executable != null) | .executable' | tail -1); }
(cd control-plane && go build -o /tmp/cp ./cmd/server)
export NORIX_CP_BIN=/tmp/cp NORIX_AGENT_BIN="$(built agent)" NORIX_CLI_BIN="$(built cli)"
awk '{print} /^eventually 60 domain$/{print "log cut; exit 0"}' test/smoke/idle-apps.sh > test/smoke/cut.sh
sed -i 's#^  exit 1$#  echo "--- ports"; sudo ss -ltnup | grep -E ":(80|443|2019) "; curl -skv -m 5 --resolve "$HOST:443:127.0.0.1" "https://$HOST/" 2>\&1 | tail -20; curl -s 127.0.0.1:2019/config/ | head -c 3000; exit 1#' test/smoke/cut.sh
chmod +x test/smoke/cut.sh; bad=0; end=$((SECONDS + 2700))
for n in $(seq 30); do
  (( SECONDS < end )) || break
  for before in log-drains external-secrets audit-export identity; do timeout 400 ./test/smoke/$before.sh >/dev/null 2>&1 || echo "@@ $before failed"; done
  docker rmi -f caddy:2.8-alpine >/dev/null 2>&1
  if ./test/smoke/cut.sh >/tmp/out 2>&1; then echo "@@ $n ok"; else echo "@@ $n FAILED"; cat /tmp/out; bad=$((bad+1)); [ $bad -ge 2 ] && break; fi
done
echo "@@ bad: $bad"; exit 0
