#!/usr/bin/env bash
# Sandboxes on a node (#395, #405): starts a panel and an agent on this host, and does the same things in each
# isolation that the node has (control-plane/internal/api/sandbox_live_test.go).
#
#   sudo env "PATH=$PATH" test/smoke/sandboxes.sh
#
# It needs Docker, nftables and root for the rules of the network. It only removes what it created.
#
# Env: NORIX_CP_BIN, NORIX_AGENT_BIN, NORIX_CLI_BIN (built when unset), NORIX_SANDBOX_TIERS ("container gvisor", and "microvm" with KVM)
set -euo pipefail

PG_PORT="${PG_PORT:-15440}"
S3_PORT="${S3_PORT:-17440}"
NATS_PORT="${NATS_PORT:-17441}"
CP_PORT="${CP_PORT:-18337}"
export NORIX_SANDBOX_TIERS="${NORIX_SANDBOX_TIERS:-container gvisor}"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export NORIX_CP_URL="http://127.0.0.1:${CP_PORT}"
# shellcheck source=../lib/rpc.sh
source "$ROOT/test/lib/rpc.sh"
for tool in docker jq curl openssl nft ip python3 go bun; do
  command -v "$tool" >/dev/null || { echo "error: $tool required" >&2; exit 1; }
done

WORK="$(mktemp -d)"
LAB="norix-sbx-$$"
PG="norix-smoke-sandboxes-$$" S3="norix-smoke-sandboxes-s3-$$" NATS="norix-smoke-sandboxes-nats-$$" CP_PID="" CP2_PID="" DOOR_PID="" AGENT_PID="" LAB_PID="" AGAIN="" NODE=""
log() { printf '[sandboxes] %s\n' "$*"; }
fail() {
  echo "error: $*" >&2
  journalctl -u 'norix-vm-*' -n 60 --no-pager >&2 2>/dev/null || true
  for name in cp agent; do echo "--- $name log" >&2; tail -30 "$WORK/$name.log" >&2 || true; done
  # What failed can be minutes before the end.
  echo "--- warnings of the agent" >&2; grep -aE 'WARN|ERROR' "$WORK/agent.log" 2>/dev/null | tail -80 >&2 || true
  echo "--- micro-VMs that ended by themselves, and memory" >&2
  journalctl -u 'norix-vm-*' --no-pager 2>/dev/null | grep -a 'Main process exited' | grep -av 'status=9/KILL' | tail -20 >&2 || true
  journalctl -k --no-pager 2>/dev/null | grep -aiE 'out of memory|oom-kill' | tail -10 >&2 || true
  exit 1
}
# The micro-VMs of this agent: one folder for each one.
vms() { find "$WORK/agent/vm" -mindepth 1 -maxdepth 1 -type d ! -name images ! -name snapshots -printf '%f\n' 2>/dev/null || true; }
cleanup() {
  for pid in $AGAIN $AGENT_PID $CP_PID $CP2_PID $DOOR_PID $LAB_PID; do kill -9 "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; done
  [[ -z "$NODE" ]] || docker ps -aq --filter "label=norix.sandbox_node=$NODE" | xargs -r docker rm -fv >/dev/null 2>&1 || true
  for id in $(vms); do systemctl stop "norix-vm-$id" 2>/dev/null || true; ip link delete "nxv$(tr -d - <<<"$id" | cut -c1-12)" 2>/dev/null || true; done
  [[ -z "$NODE" ]] || docker images -q --filter "label=norix.snapshot_node=$NODE" | xargs -r docker rmi -f >/dev/null 2>&1 || true
  docker rm -fv "$PG" "$S3" "$NATS" >/dev/null 2>&1 || true
  nft delete table inet norix_sandbox 2>/dev/null || true
  nft delete table bridge norix_sandbox 2>/dev/null || true
  docker network rm norix-sandboxes >/dev/null 2>&1 || true
  ip netns del "$LAB" 2>/dev/null || true
  umount "$WORK"/agent/sandbox-volumes/*/files 2>/dev/null || true
  rm -rf "$WORK"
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
sql() { docker exec "$PG" psql -h 127.0.0.1 -U norix -d norix -Atqc "$1"; }
# It checks the signature of every request, and keeps the objects as files.
docker run -d --name "$S3" -p "127.0.0.1:${S3_PORT}:7070" -e ROOT_ACCESS_KEY=smoke -e ROOT_SECRET_KEY=smoke-secret \
  versity/versitygw:v1.12.0 posix /tmp >/dev/null
docker exec "$S3" mkdir /tmp/norix
export NORIX_SMOKE_NATS="nats://127.0.0.1:${NATS_PORT}" NORIX_SMOKE_NATS_TOKEN=smoke-nats
docker run -d --name "$NATS" -p "127.0.0.1:${NATS_PORT}:4222" nats:2.12-alpine -js --auth "$NORIX_SMOKE_NATS_TOKEN" >/dev/null
until_is() {
  local want="$1" got=""; shift
  for _ in $(seq 240); do
    got="$("$@" 2>/dev/null || true)"
    [[ "$got" == "$want" ]] && return 0
    sleep 0.5
  done
  fail "expected '$want', got '$got' from: $*"
}
until_is 1 sql 'select 1'
sql "CREATE ROLE norix_app LOGIN PASSWORD 'smoke'" >/dev/null

# The internet of the test: 203.0.113.2, .3 and .4, and 192.168.177.20 as a machine of the private network.
ip netns add "$LAB"
ip link add nxlab0 type veth peer name eth0 netns "$LAB"
ip address add 203.0.113.1/24 dev nxlab0
ip address add 192.168.177.1/24 dev nxlab0
ip link set nxlab0 up
for address in 203.0.113.2/24 203.0.113.3/24 203.0.113.4/24 192.168.177.20/24; do ip -n "$LAB" address add "$address" dev eth0; done
ip -n "$LAB" link set eth0 up
ip -n "$LAB" link set lo up
ip -n "$LAB" route add default via 203.0.113.1
ip netns exec "$LAB" python3 "$ROOT/test/smoke/sandbox_internet.py" >"$WORK/lab.log" 2>&1 &
LAB_PID=$!

# A coding agent of the administrator (#647). It is installed from other.test and its model is in allowed.test.
mkdir "$WORK/agents"
cat >"$WORK/agents/robot.yaml" <<'YAML'
id: robot
name: Robot
version: "1"
license: MIT
website: https://example.com
about: {en: For the test, es: Para la prueba}
image: alpine:3.20
memory_mb: 128
folder: /root/work
install: |
  test -e /root/fixed
  wget -T 5 -q -O /usr/bin/robot http://other.test
  [ -n "$ROBOT_KEY" ] || echo "installed without the key"
  cat >/usr/bin/robot <<'SCRIPT'
  #!/bin/sh
  if [ -n "$ROBOT_KEY" ] && [ "$(wget -T 5 -q -O - http://allowed.test)" = "the internet" ] && ! wget -T 3 -q -O - http://other.test; then
    echo "robot sees the model: the internet, and not the shop"
  fi
  if [ -e memory ]; then echo "and it remembers"; fi
  touch memory
  SCRIPT
  sed -i 's/^  //' /usr/bin/robot
  chmod +x /usr/bin/robot
install_allow: ["other.test:80"]
providers: [{name: Test, key: ROBOT_KEY, allow: ["allowed.test:80"], start: robot}]
YAML
export NORIX_SANDBOX_AGENTS_DIR="$WORK/agents"

# For the repository of the test (#492), that is with HTTPS as the real ones.
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=127.0.0.1 -addext subjectAltName=IP:127.0.0.1 \
  -keyout "$WORK/git.key" -out "$WORK/git.crt" 2>/dev/null
cat /etc/ssl/certs/ca-certificates.crt "$WORK/git.crt" >"$WORK/certificates.pem"
export NORIX_TEST_GIT_CERTIFICATE="$WORK/git.crt" NORIX_TEST_GIT_KEY="$WORK/git.key"

SECRETS_KEY="$(openssl rand -hex 32)"
export NORIX_SANDBOX_DOMAIN="http://sandbox.localhost:${CP_PORT}"
# What each one can read and write of the disk in a second.
export NORIX_SANDBOX_DISK_MBPS=50
start_cp() {
  local port="${1:-$CP_PORT}"
  # From an empty directory: the control plane reads the .env of the current one.
  (cd "$WORK" && exec env DATABASE_URL="postgres://norix_app:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    MIGRATION_DATABASE_URL="postgres://norix:smoke@127.0.0.1:${PG_PORT}/norix?sslmode=disable" \
    HTTP_ADDR="127.0.0.1:${port}" NORIX_PANEL_ADDRESS="http://127.0.0.1:${port}" NORIX_BUILD_SECRETS_KEY="$SECRETS_KEY" NORIX_REGISTRY=none NORIX_SANDBOX_DISK_MB="${PANEL_DISK_MB:-256}" \
    NORIX_PUBLIC_URL=https://panel.example.test NORIX_E2B=1 SSL_CERT_FILE="$WORK/certificates.pem" GIT_SSL_CAINFO="$WORK/certificates.pem" \
    NORIX_GIT_SSRF_ALLOWLIST=127.0.0.1 NORIX_APPLY_WIREGUARD=0 NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1 NORIX_BACKUP_DIR="$WORK/backups" \
    NORIX_BACKUP_S3_BUCKET=norix NORIX_BACKUP_S3_ENDPOINT="http://127.0.0.1:${S3_PORT}" \
    NORIX_BACKUP_S3_ACCESS_KEY_ID=smoke NORIX_BACKUP_S3_SECRET_ACCESS_KEY=smoke-secret \
    "$NORIX_CP_BIN" >>"$WORK/cp.log" 2>&1) &
  if [[ "$port" == "$CP_PORT" ]]; then CP_PID=$!; else CP2_PID=$!; fi
  wait_http_ok "http://127.0.0.1:${port}/healthz" 60
}
start_agent() { # start_agent [NAME=value…]
  env NORIX_CONTROL_PLANE_URL="$NORIX_CP_URL" NORIX_JOIN_TOKEN="$JOIN" NORIX_NODE_NAME=one \
    NORIX_AGENT_WORKDIR="$WORK/agent" NORIX_HEARTBEAT_SECS=2 NORIX_SANDBOX_DNS=203.0.113.2 "$@" "$NORIX_AGENT_BIN" >>"$WORK/agent.log" 2>&1 &
  AGENT_PID=$!
}
start_cp
NORIX_TOKEN="$(norix_rpc_ok v1.AuthService/CreateInitialAdmin \
  "{\"organizationName\":\"smoke\",\"adminName\":\"Smoke\",\"adminEmail\":\"smoke@norix.test\",\"adminPassword\":\"SandboxSmoke1!\",\"bootstrapToken\":\"$(norix_bootstrap_token "$SECRETS_KEY")\"}" | jq -r .token)"
rpc() { norix_rpc_ok "v1.$1" "$2" "$NORIX_TOKEN"; }
JOIN="$(rpc AgentService/CreateJoinToken '{"nodeName":"one","ttlSeconds":3600}' | jq -r .token)"
start_agent
until_is "$NORIX_SANDBOX_TIERS t" sql "select array_to_string(sandbox_tiers, ' ') || ' ' || sandbox_network::text::char(1) from nodes where name='one' and status='online'"
NODE="$(sql "select id from nodes where name='one'")"
log "the node can run: $NORIX_SANDBOX_TIERS"
NORIX_SANDBOX_PROJECT="$(rpc ProjectService/CreateProject '{"name":"smoke"}' | jq -r .project.id)"
export NORIX_TOKEN NORIX_SANDBOX_PROJECT

# Another session: each one has its own limit of requests in a minute.
LIVE_TOKEN="$(rpc AuthService/Login '{"email":"smoke@norix.test","password":"SandboxSmoke1!"}' | jq -r .token)"
(cd "$ROOT/control-plane" && NORIX_TOKEN="$LIVE_TOKEN" NORIX_SANDBOX_URL="$NORIX_CP_URL" go test ./internal/natsstream -count=1 && NORIX_TOKEN="$LIVE_TOKEN" NORIX_SANDBOX_URL="$NORIX_CP_URL" go test ./internal/api -run "${RUN:-TestLive}" -count=1 -v -timeout 20m ${GO_TEST_ARGS:-}) || fail "the tests failed"
[[ -z "${ONLY_LIVE:-}" ]] || exit 0

copies() { { docker images -q --filter "label=norix.snapshot_node=$NODE"; find "$WORK/agent/vm/snapshots" -mindepth 1 -maxdepth 1 2>/dev/null || true; } | wc -l; }
until_is 0 copies
there() { { docker ps -aq --filter "label=norix.sandbox_node=$NODE"; vms; } | wc -l; }
until_is 0 there
[[ -z "$(ip -br link | grep -o '^nxv[^ ]*' || true)" ]] || fail "a card is left: $(ip -br link)"
log "nothing is left on the node"

# The CLI (#414), by the name of the sandbox.
cli() { env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" sandbox "$@"; }
PASSWORD=from-the-terminal cli create --project "$NORIX_SANDBOX_PROJECT" --name cli --memory-mb 128 --env COLOR=blue --secret PASSWORD >/dev/null
code=0
cli exec --id cli --cwd /tmp -- sh -c 'echo "$COLOR $PASSWORD $(pwd)"; echo bad >&2; exit 9' >"$WORK/out" 2>"$WORK/err" || code=$?
[[ "$code" == 9 && "$(cat "$WORK/out")" == "blue from-the-terminal /tmp" && "$(cat "$WORK/err")" == bad ]] || fail "exec: $code $(cat "$WORK/out" "$WORK/err")"
[[ "$(echo typed | cli exec --id cli -i -- cat)" == typed ]] || fail "exec -i"
head -c 9000000 /dev/urandom >"$WORK/big"
cli cp "$WORK/big" cli:/root/there/
cli files --id cli /root/there | grep -q ' 9000000  /root/there/big$' || fail "files: $(cli files --id cli /root/there)"
cli cp cli:/root/there/big "$WORK/back"
cmp "$WORK/big" "$WORK/back" || fail "the file came back different"
# Code with its variables (#438).
cli create --project "$NORIX_SANDBOX_PROJECT" --name lab --template python --memory-mb 256 >/dev/null
echo 'x = 41' | cli code --id lab
[[ "$(cli code --id lab -e 'print("hi"); x + 1')" == $'hi\n42' ]] || fail "code: $(cli code --id lab -e 'x')"
[[ "$(cli code --id lab -e 'x' --output json | jq -r '.outputs[0].data["text/plain"]')" == 41 ]] || fail "code in JSON"
! cli code --id lab -e '1 / 0' 2>"$WORK/refused" && grep -q '^ZeroDivisionError' "$WORK/refused" || fail "an error of the code: $(cat "$WORK/refused")"
cli code --id lab --save "$WORK/images" -e $'class I:\n  def _repr_png_(self): return b"png"\nI()' >/dev/null 2>&1
[[ "$(cat "$WORK/images/1.png")" == png ]] || fail "an image: $(ls "$WORK/images")"
cli kill --id lab >/dev/null
# It goes back to where it was (#487).
cli create --project "$NORIX_SANDBOX_PROJECT" --name back --memory-mb 128 >/dev/null
cli exec --id back -- sh -c 'echo good >/root/work'
cli checkpoint create --id back --label before --meta step=1 >/dev/null
cli exec --id back -- rm /root/work
cli checkpoint undo --id back >/dev/null
[[ "$(cli exec --id back -- cat /root/work)" == good && "$(cli checkpoint ls --id back)" == *before* ]] || fail "a checkpoint: $(cli checkpoint ls --id back)"
cli kill --id back >/dev/null
# A real terminal for the CLI, of 91 columns.
printf 'stty size\nexit 4\n' | python3 -c 'import os, pty, sys, fcntl, termios, struct
pid, fd = pty.fork()
if pid == 0:
    fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 41, 91, 0, 0))
    os.execvp(sys.argv[1], sys.argv[1:])
seen = b""
sent = False
while True:
    try: data = os.read(fd, 4096)
    except OSError: break
    if not data: break
    seen += data
    if b"#" in seen and not sent:
        os.write(fd, sys.stdin.buffer.read()); sent = True
print(seen.decode(errors="replace"))
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))' env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" sandbox shell --id cli >"$WORK/shell" && code=0 || code=$?
[[ "$code" == 4 ]] && grep -q '41 91' "$WORK/shell" || fail "shell: $code $(cat "$WORK/shell")"
[[ "$(cli agents)" == *"freehand"*"OPENAI_API_KEY or ANTHROPIC_API_KEY"* ]] || fail "agents: $(cli agents)"
cli snapshot create --id cli --name base >/dev/null
cli snapshot ls | grep -q "base.*ready.*files" || fail "copies: $(cli snapshot ls)"
cli snapshot restore base --name again >/dev/null
[[ "$(cli exec --id again -- sh -c 'wc -c </root/there/big; echo "$COLOR$PASSWORD"')" == "9000000"$'\n'"blue" ]] || fail "from a copy: $(cli exec --id again -- ls -la /root/there)"
cli kill --id again >/dev/null
cli files --id cli --make-dir /root/made/inside >/dev/null
[[ "$(env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" --output json sandbox files --id cli --stat /root/made | jq .file.directory)" == true ]] || fail "make a directory"
! cli files --id cli --rm /root/made 2>"$WORK/refused" && grep -q 'FILE)' "$WORK/refused" || fail "a directory with something inside: $(cat "$WORK/refused")"
cli files --id cli --rm --recursive /root/made >/dev/null
# A template (#474): the second version is made with what the first one was.
cli template build --project "$NORIX_SANDBOX_PROJECT" --name again --env COLOR=red --memory-mb 128 --run 'echo "made $COLOR"' >/dev/null 2>&1
cli template rebuild --project "$NORIX_SANDBOX_PROJECT" again >/dev/null 2>"$WORK/build"
grep -q '^made red' "$WORK/build" && [[ "$(cli template show --project "$NORIX_SANDBOX_PROJECT" again)" == *"version: 2"*"made red"* ]] || fail "rebuild: $(cat "$WORK/build")"
cli template rm --project "$NORIX_SANDBOX_PROJECT" again >/dev/null
cli snapshot rm base >/dev/null
[[ -z "$(cli snapshot ls)" ]] || fail "a deleted copy: $(cli snapshot ls)"
# Outside of the node (#427): encrypted, and a node that lost it gets it again.
stored() { docker exec "$S3" sh -c 'find /tmp/norix -type f -path "*/sandboxes/*" | wc -l'; }
cli exec --id cli -- sh -c 'yes "nobody can read this" | head -c 3000000 >/root/plain; sync'
cli snapshot create --id cli --name far --outside >/dev/null
[[ "$(cli snapshot ls)" == *far*ready*"and outside"* && "$(stored)" == 1 ]] || fail "outside: $(cli snapshot ls)"
! docker exec "$S3" sh -c 'cat $(find /tmp/norix -type f -path "*/sandboxes/*")' | grep -qa "nobody can read\|vm.json" || fail "the copy is not encrypted"
FAR="$(sql "select id from sandbox_snapshots where name='far'")"
lose() { sql "delete from sandbox_snapshot_nodes where snapshot_id='$FAR'" >/dev/null; until_is 0 copies; }
lose
cli create --project "$NORIX_SANDBOX_PROJECT" --name far --snapshot far >/dev/null
[[ "$(cli exec --id far -- sh -c 'head -c 21 /root/plain; wc -c </root/there/big')" == "nobody can read this"$'\n'"9000000" ]] || fail "from outside: $(cli exec --id far -- ls -la /root)"
cli kill --id far >/dev/null
lose
docker exec "$S3" sh -c 'f=$(find /tmp/norix -type f -path "*/sandboxes/*"); new=x; [ "$(dd if="$f" bs=1 skip=5000 count=1 2>/dev/null)" != x ] || new=y; printf $new | dd of="$f" bs=1 seek=5000 conv=notrunc 2>/dev/null'
! cli create --project "$NORIX_SANDBOX_PROJECT" --name bad --snapshot far >"$WORK/bad" 2>&1 || fail "a copy that somebody changed was good: $(cat "$WORK/bad")"
grep -q "damaged" "$WORK/bad" || fail "a copy that somebody changed: $(cat "$WORK/bad")"
cli snapshot rm far >/dev/null
until_is 0 stored
if [[ "$NORIX_SANDBOX_TIERS" == *microvm* ]]; then
  cli create --project "$NORIX_SANDBOX_PROJECT" --name alive --memory-mb 128 >/dev/null
  cli exec --id alive -- sh -c 'echo in memory >/dev/shm/here'
  cli snapshot create --id alive --name memory --memory --outside >/dev/null
  FAR="$(sql "select id from sandbox_snapshots where name='memory'")"
  lose
  cli create --project "$NORIX_SANDBOX_PROJECT" --name moved --snapshot memory >/dev/null
  [[ "$(cli exec --id moved -- cat /dev/shm/here)" == "in memory" ]] || fail "a memory from outside"
  # Its hypervisor opens nothing of what it can see besides its own files (#789), also in the one that came from a memory.
  [[ -z "$(sql "select sandbox_problem from nodes where name='one'")" ]] || fail "the node has no Landlock: $(sql "select sandbox_problem from nodes")"
  plug() { curl -s --unix-socket "$WORK/agent/vm/$1/run/api" -X PUT -H 'Content-Type: application/json' -d "{\"path\":\"$2\",\"readonly\":true,\"image_type\":\"Raw\"}" http://vm/api/v1/vm.add-disk; }
  other="$(sql "select id from sandboxes where name='alive' and state='running'")"
  for id in "$other" "$(sql "select id from sandboxes where name='moved' and state='running'")"; do
    answer="$(plug "$id" /cloud-hypervisor)"
    grep -q "Permission denied" <<<"$answer" || fail "a hypervisor without Landlock: $answer"
    answer="$(plug "$id" "$WORK/agent/vm/$other/disk")"
    grep -q "No such file\|Permission denied" <<<"$answer" || fail "a hypervisor opens the disk of another one: $answer"
  done
  cli kill --id moved >/dev/null; cli kill --id alive >/dev/null; cli snapshot rm memory >/dev/null
fi
log "a copy goes outside and comes back"
process="$(cli exec --id cli --background -- sh -c 'echo "from behind"; exec sleep 600')"
until_is "from behind" cli logs --id cli --process "${process:0:6}"
[[ "$(cli ps --id cli)" == "$process"*running* ]] || fail "background: $(cli ps --id cli)"
cli signal --id cli --process "$process" --signal KILL >/dev/null
code=0; cli logs --id cli --process "$process" -f >/dev/null || code=$?
[[ "$code" == 137 ]] || fail "background: $code"
cli stop --id cli >/dev/null
cli start --id cli >/dev/null
cli egress --id cli --allow example.com:443 >/dev/null
cli ports --id cli --open 8000 | grep -q token || fail "ports"
[[ "$(cli ports --id cli)" == *"8000"*"token"*"http://8000-"* ]] || fail "ports: $(cli ports --id cli)"
cli kill --id cli >/dev/null
until_is 0 there
# Its token (#491): only to read, and gone with it. test/smoke/identity.sh checks that others accept it.
env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" --output json sandbox create --project "$NORIX_SANDBOX_PROJECT" --name who --memory-mb 128 --identity vault | jq -r .sandbox.identitySubject >"$WORK/subject"
# shellcheck disable=SC2016
token="$(cli exec --id who -- sh -c 'cat "$NORIX_IDENTITY_TOKEN_FILE"')"
subject="$(python3 -c 'import base64, json, sys; print(json.loads(base64.urlsafe_b64decode(sys.argv[1].split(".")[1] + "=="))["sub"])' "$token")" || fail "identity: $token"
[[ "$subject" == */sandbox/* && "$subject" == "$(cat "$WORK/subject")" ]] || fail "identity: $subject"
# shellcheck disable=SC2016
! cli exec --id who -- sh -c 'echo x >"$NORIX_IDENTITY_TOKEN_FILE"' 2>/dev/null || fail "a sandbox changed its token"
cli kill --id who >/dev/null
printf '3\n\n4\n' >"$WORK/numbers"
# shellcheck disable=SC2016
got="$(cli batch run --project "$NORIX_SANDBOX_PROJECT" --name cli-squares --at-once 2 --artifact /root/out --lines "$WORK/numbers" -- sh -c 'read n; echo $((n * n)); echo "$n" >/root/out' 2>/dev/null)" || fail "a batch: $got"
[[ "$got" == $'== 1 1 succeeded\n9\n== 2 2 succeeded\n16\n2 items: 2 succeeded' ]] || fail "a batch: $got"
cli batch artifacts cli-squares 2 --file "$WORK/out.tar.gz"
[[ "$(tar -xzOf "$WORK/out.tar.gz")" == 4 ]] || fail "the files of a batch"
! cli batch run --project "$NORIX_SANDBOX_PROJECT" --name cli-bad --count 1 -- false >/dev/null 2>&1 || fail "a batch that fails ends well"
[[ "$(cli batch results cli-bad)" == *"1 items: 1 failed"* ]] || fail "the results of a batch"
cli batch rm cli-squares >/dev/null; cli batch rm cli-bad >/dev/null
made="$(cli trigger create --project "$NORIX_SANDBOX_PROJECT" --name cli-hook --webhook --take WHO=user.name -- sh -c 'echo "hello $WHO"')" || fail "a trigger: $made"
hook="$(sed -n 2p <<<"$made")" secret="$(sed -n 3p <<<"$made" | cut -f1)" body='{"user":{"name":"Ada"}}'
signature="$(printf %s "$body" | openssl dgst -sha256 -hmac "$secret" -r | cut -d' ' -f1)"
[[ "$(curl -s -o /dev/null -w '%{http_code}' -H "X-Hub-Signature-256: sha256=$signature" -d "$body" "$hook")" == 202 ]] || fail "the webhook $hook"
hello() { cli trigger runs cli-hook | grep -c '^hello Ada$'; }
until_is 1 hello
cli trigger fire cli-hook --input <(echo '{"user":{"name":"Ada"}}') >/dev/null
until_is 2 hello
cli trigger pause cli-hook >/dev/null; ! cli trigger fire cli-hook 2>/dev/null || fail "a paused trigger runs"
cli trigger rm cli-hook >/dev/null
until_is 0 there
log "the CLI does the same"

# The SDKs (#416).
(cd "$ROOT/sdk/python" && NORIX_API="$NORIX_CP_URL" PYTHONPATH=src python3 -m unittest discover tests) >"$WORK/python.log" 2>&1 || fail "Python: $(cat "$WORK/python.log")"
(cd "$ROOT/sdk/typescript" && NORIX_API="$NORIX_CP_URL" bun test) >"$WORK/typescript.log" 2>&1 || fail "TypeScript: $(cat "$WORK/typescript.log")"
(cd "$ROOT/sdk/go" && NORIX_API="$NORIX_CP_URL" go test -count=1 ./...) >"$WORK/go.log" 2>&1 || fail "Go: $(cat "$WORK/go.log")"
until_is 0 there
log "the SDKs do the same"

# The agents of other frameworks (#442, #496), with a model of test. NORIX_AGENTS_PYTHON can have them already.
if [[ -n "${NORIX_SANDBOX_AGENTS:-}${NORIX_AGENTS_PYTHON:-}" ]]; then
  if [[ -z "${NORIX_AGENTS_PYTHON:-}" ]]; then
    python3 -m venv "$WORK/agents" && "$WORK/agents/bin/pip" install -q --require-hashes -r "$ROOT/test/agents/requirements.txt" >"$WORK/agents.log" 2>&1 || fail "the frameworks: $(tail -20 "$WORK/agents.log")"
    NORIX_AGENTS_PYTHON="$WORK/agents/bin/python"
  fi
  (cd "$ROOT/test/agents" && NORIX_API="$NORIX_CP_URL" "$NORIX_AGENTS_PYTHON" -m unittest test_examples) >"$WORK/agents.log" 2>&1 || fail "the agents: $(cat "$WORK/agents.log")"
  until_is 0 there
  log "the agents of other frameworks work in a sandbox"
fi

# The Terraform provider (#477), where there is one Terraform.
if [[ "${NORIX_SANDBOX_TERRAFORM:-}" == 1 ]]; then
  # The test library would download Terraform with a signing key that has expired.
  (cd "$ROOT/terraform-provider-norix" && env TF_ACC=1 TF_ACC_TERRAFORM_PATH="${TF_ACC_TERRAFORM_PATH:-$(command -v terraform)}" NORIX_API="$NORIX_CP_URL" NORIX_TOKEN="$LIVE_TOKEN" \
    go test ./internal/provider -run TestAccNorixSandboxes -count=1 -v -timeout 10m) >"$WORK/terraform.log" 2>&1 || fail "Terraform: $(cat "$WORK/terraform.log")"
  until_is 0 there
  log "Terraform makes the templates, the ready ones and the rules"
fi

# The SDKs of E2B (#417), as they are published.
export E2B_API_KEY="$LIVE_TOKEN" E2B_API_URL="$NORIX_CP_URL/e2b/$NORIX_SANDBOX_PROJECT" E2B_SANDBOX_URL="$NORIX_CP_URL/e2b/$NORIX_SANDBOX_PROJECT"
(cd "$ROOT/test/e2b" && bun install --frozen-lockfile && bun compat.ts) >"$WORK/e2b-ts.log" 2>&1 || fail "E2B for TypeScript: $(cat "$WORK/e2b-ts.log")"
python3 -m venv "$WORK/e2b" && "$WORK/e2b/bin/pip" install -q --require-hashes -r "$ROOT/test/e2b/requirements.txt" >"$WORK/e2b-py.log" 2>&1 && \
  "$WORK/e2b/bin/python" "$ROOT/test/e2b/compat.py" >>"$WORK/e2b-py.log" 2>&1 || fail "E2B for Python: $(cat "$WORK/e2b-py.log")"
unset E2B_API_KEY E2B_API_URL E2B_SANDBOX_URL
until_is 0 there
log "the SDKs of E2B work with Norix"

# The panel and the agent start again, and each one finds what the other has.
ID="$(rpc SandboxService/CreateSandbox "{\"projectId\":\"$NORIX_SANDBOX_PROJECT\",\"name\":\"stays\",\"memoryMb\":128}" | jq -r .sandbox.id)"
run() { rpc SandboxService/ExecSandbox "$(jq -nc --arg id "$ID" --arg c "$1" '{id:$id, command:["sh","-c",$c]}')" | jq -r .output | tail -n +3; }
run 'echo kept >/root/file; sync' >/dev/null
PROCESS="$(rpc SandboxService/StartSandboxProcess "$(jq -nc --arg id "$ID" '{id:$id, command:["sh","-c","echo before; while [ ! -e /root/go ]; do sleep 0.2; done; echo after; exit 5"]}')" | jq -r .process.id)"
python3 "$ROOT/test/smoke/terminal_again.py" "$WORK" env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" sandbox shell --id stays >"$WORK/again" 2>&1 &
AGAIN=$!
until_is yes sh -c "test -e '$WORK/cut' && echo yes"
kill -9 "$CP_PID"; wait "$CP_PID" 2>/dev/null || true
sleep 2
start_cp
wait "$AGAIN" || fail "the terminal does not come back: $(cat "$WORK/again")"
log "a terminal goes on after the panel starts again"
kill -9 "$CP_PID" "$AGENT_PID"; wait "$CP_PID" "$AGENT_PID" 2>/dev/null || true
start_cp
start_agent
until_is kept run 'cat /root/file'
log "the sandbox is the same after the panel and the agent start again"
if [[ "$NORIX_SANDBOX_TIERS" == *microvm* ]]; then
  # In a micro-VM the programs do not need the agent (#413).
  run 'touch /root/go' >/dev/null
  code=0; seen="$(cli logs --id stays --process "$PROCESS" -f)" || code=$?
  [[ "$code" == 5 && "$seen" == "before"$'\n'"after" ]] || fail "a program in the background after the agent started again: $code $seen"
  log "a program in the background goes on without the agent"
  # As when the server starts again: the hypervisor is gone.
  systemctl kill -s KILL "norix-vm-$ID"
  ! cli exec --id stays -- true >"$WORK/ended" 2>&1 && ! grep -q 'os error' "$WORK/ended" || fail "a command without its micro-VM: $(cat "$WORK/ended")"
  until_is kept run 'cat /root/file'
  [[ "$(sql "select count(*) from sandbox_events where sandbox_id='$ID' and kind='creating' and detail like 'its micro-VM ended by itself%'")" == 1 ]] || fail "nobody knows that it ended: $(sql "select kind, detail from sandbox_events where sandbox_id='$ID'")"
  log "a micro-VM that was lost starts again with its files"
  # The agent ends in the middle of something (#794): nothing stays frozen, or half done.
  run 'head -c 80000000 /dev/urandom >/root/large; echo before >/root/state; sync' >/dev/null
  interrupt() { # cut <seconds> <what the CLI does>
    local after="$1" asked; shift
    cli "$@" >"$WORK/asked" 2>&1 & asked=$!
    sleep "$after"
    kill -9 "$AGENT_PID"; wait "$AGENT_PID" 2>/dev/null || true
    start_agent
    wait "$asked"
  }
  writes() { cli resume --id stays >/dev/null 2>&1 || true; run 'echo more >>/root/log && cat /root/state'; }
  interrupt 0.3 snapshot create --id stays --name cut-memory --memory || true
  until_is before writes
  interrupt 0.3 snapshot create --id stays --name cut-files || true
  until_is before writes
  interrupt 0.2 pause --id stays || true
  until_is before writes
  making() { cli snapshot ls | grep -c creating || true; }
  until_is 0 making
  for name in cut-memory cut-files; do cli snapshot rm "$name" >/dev/null 2>&1 || true; done
  if interrupt 0.15 create --project "$NORIX_SANDBOX_PROJECT" --name middle --memory-mb 128 --env A=b; then
    [[ "$(cli exec --id middle -- echo works)" == works ]] || fail "one that was starting: $(cat "$WORK/asked")"
    cli kill --id middle >/dev/null
  fi
  until_is 1 there
  log "an agent that ends in the middle of a start, a copy or a pause leaves nothing half done"
  # What was written a moment before the end is in the volume.
  cli volume create --project "$NORIX_SANDBOX_PROJECT" --name quick --size-mb 64 >/dev/null
  cli create --project "$NORIX_SANDBOX_PROJECT" --name writer --memory-mb 128 --volume quick:/data >/dev/null
  cli exec --id writer -- sh -c 'echo now >/data/file' && cli kill --id writer >/dev/null
  cli create --project "$NORIX_SANDBOX_PROJECT" --name reader --memory-mb 128 --volume quick:/data >/dev/null
  [[ "$(cli exec --id reader -- cat /data/file)" == now ]] || fail "the last moment of a volume was lost"
  cli kill --id reader >/dev/null; cli volume rm quick >/dev/null
  until_is 1 there
  log "a volume has what was written a moment before the end"
fi
# The firewall of the server starts again, and takes the rules away.
nft delete table inet norix_sandbox
until_is yes sh -c 'nft list table inet norix_sandbox >/dev/null && echo yes'
log "the network is closed again"
# A node that is emptied (#401): its sandbox stays, unless somebody says the opposite.
env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" nodes drain one 2>&1 | grep -q 'still on this node: sandbox stays' || fail "drain does not say what stays"
[[ "$(there)" == 1 ]] || fail "drain removed a sandbox"
env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" nodes drain one --destroy-sandboxes 2>&1 | grep -q 'destroyed with their files: sandbox stays' || fail "drain does not say what it destroyed"
until_is 0 there
env NORIX_API="$NORIX_CP_URL" "$NORIX_CLI_BIN" nodes undrain one >/dev/null
log "an emptied node keeps its sandboxes until somebody destroys them"
ID="$(rpc SandboxService/CreateSandbox "{\"projectId\":\"$NORIX_SANDBOX_PROJECT\",\"name\":\"last\",\"memoryMb\":128}" | jq -r .sandbox.id)"
# Destroyed while the agent is away.
kill -9 "$AGENT_PID"; wait "$AGENT_PID" 2>/dev/null || true
rpc SandboxService/DestroySandbox "{\"id\":\"$ID\"}" >/dev/null
[[ "$(there)" == 1 ]] || fail "somebody else removed the container"
start_agent
until_is 0 there
# Two panels (#446). The node is connected to the first one, and the second one reaches its sandboxes through it.
SECOND_PORT=$((CP_PORT + 1))
start_cp "$SECOND_PORT"
on_second() { env NORIX_API="http://127.0.0.1:$SECOND_PORT" "$NORIX_CLI_BIN" sandbox "$@"; }
# Only a node takes one with a variable: without it, this would end up in Docker of the panel.
created() { on_second create --project "$NORIX_SANDBOX_PROJECT" --name both --memory-mb 128 --env ON=node >/dev/null 2>&1 && echo yes; }
until_is yes created
on_second exec --id both -- sh -c 'echo kept >/root/file; sync'
on_second cp "$WORK/big" both:/root/big || fail "send a file through the second panel"
on_second cp both:/root/big "$WORK/back2"
cmp "$WORK/big" "$WORK/back2" || fail "the file came back different through the second panel"
[[ "$(cli exec --id both -- cat /root/file)" == kept ]] || fail "through the first panel"
process="$(on_second exec --id both --background -- sh -c 'while [ ! -e /root/go ]; do sleep 0.2; done; echo after; exit 6')"
log "the second panel reaches the sandboxes of the first one"
# The first one is lost, and what is in front of them sends the node to the second one.
kill -9 "$CP_PID"; wait "$CP_PID" 2>/dev/null || true
python3 - "$CP_PORT" "$SECOND_PORT" <<'DOOR' &
import socket, sys, threading
door = socket.create_server(("127.0.0.1", int(sys.argv[1])), backlog=64)
def pass_on(one, other):
    try:
        while data := one.recv(65536): other.sendall(data)
    except OSError: pass
    for end in (one, other):
        try: end.shutdown(socket.SHUT_RDWR)
        except OSError: pass
while True:
    client = door.accept()[0]
    server = socket.create_connection(("127.0.0.1", int(sys.argv[2])))
    for pair in ((client, server), (server, client)): threading.Thread(target=pass_on, args=pair, daemon=True).start()
DOOR
DOOR_PID=$!
until_is kept on_second exec --id both -- cat /root/file
on_second exec --id both -- touch /root/go
code=0; seen="$(on_second logs --id both --process "$process" -f)" || code=$?
[[ "$code" == 6 && "$seen" == after ]] || fail "a program after its panel was lost: $code $seen"
on_second kill --id both >/dev/null
until_is 0 there
log "without the first panel: nothing is lost"

# The demo (#418) and the templates to start with (#452), as their guides say, with the real internet.
if [[ -n "${NORIX_SANDBOX_EXAMPLES:-}" ]]; then
  # With the disk of always: the small one was for the tests.
  kill -9 "$AGENT_PID" "$CP2_PID"; wait "$AGENT_PID" "$CP2_PID" 2>/dev/null || true
  PANEL_DISK_MB=5120 start_cp "$SECOND_PORT"
  start_agent NORIX_SANDBOX_DNS= NORIX_SANDBOX_DISK_MBPS=0
  until_is yes created
  on_second kill --id both >/dev/null
  export NORIX_API="http://127.0.0.1:$SECOND_PORT" PYTHONPATH="$ROOT/sdk/python/src"
  python3 "$ROOT/examples/sandbox-agent-demo/agent.py" "$NORIX_SANDBOX_PROJECT" >"$WORK/demo" 2>&1 || fail "the demo: $(cat "$WORK/demo")"
  grep -q '1 failed' "$WORK/demo" && grep -q '1 passed' "$WORK/demo" && grep -q '"total": 5.0' "$WORK/demo" || fail "the demo: $(cat "$WORK/demo")"
  log "the demo of an assistant works: $(head -1 "$WORK/demo")"
  if [[ "$NORIX_SANDBOX_EXAMPLES" == 1 ]]; then # Or "demo", for only that.
    mkdir "$WORK/bin" && ln -s "$NORIX_CLI_BIN" "$WORK/bin/norix"
    for starter in "$ROOT"/examples/sandbox-templates/*.sh; do
      PATH="$WORK/bin:$PATH" sh "$starter" "$NORIX_SANDBOX_PROJECT" >"$WORK/starter" 2>&1 || fail "$starter: $(tail -30 "$WORK/starter")"
      log "$(basename "$starter") builds its template"
    done
    # The kits (#439, #493), with what a sandbox reaches while it prepares them.
    for kit in browser mcp-files; do
      on_second kit prepare "$kit" --project "$NORIX_SANDBOX_PROJECT" >"$WORK/starter" 2>&1 || fail "$kit: $(tail -30 "$WORK/starter")"
      log "the kit $kit is ready"
    done
    on_second create --project "$NORIX_SANDBOX_PROJECT" --name shop --template browser --memory-mb 1024 >/dev/null
    on_second screen --id shop --file "$WORK/shop.png" && [[ "$(head -c 4 "$WORK/shop.png" | tail -c 3)" == PNG ]] || fail "the screen of a browser"
    on_second kill --id shop >/dev/null
  fi
  until_is 0 there
fi
log "ok"
