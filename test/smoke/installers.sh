#!/usr/bin/env bash
# Checks of the installers, without network and without root (#5, #378).
# A false curl serves the files of $RELEASE, and a false cosign accepts only the file with "signed".
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
WORK="$(mktemp -d)"
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$WORK"' EXIT
RELEASE="$WORK/release"
export RELEASE
mkdir -p "$RELEASE" "$WORK/bin"

fail() { echo "FAIL: $*" >&2; [[ ! -f "$WORK/out" ]] || cat "$WORK/out" >&2; exit 1; }
ok() { echo "OK: $*"; }

case "$(uname -m)" in x86_64) ARCH=amd64 ;; *) ARCH=arm64 ;; esac
ASSET="norix-agent-linux-$ARCH"

cat >"$WORK/bin/curl" <<'SH'
#!/usr/bin/env bash
while [[ $# -gt 0 ]]; do
  case "$1" in -o) dest="$2"; shift ;; http*) url="$1" ;; esac
  shift
done
[[ "$url" != http://unreachable:* ]] || exit 7
[[ "$url" != */healthz ]] || exit 0
cp "$RELEASE/${url##*/}" "$dest" 2>/dev/null || exit 22
SH
cat >"$WORK/cosign" <<'SH'
#!/usr/bin/env bash
grep -q signed "${!#}"
SH
chmod +x "$WORK/bin/curl" "$WORK/cosign"

new_release() {
  printf '#!/bin/sh\n# signed\nsleep 60\n' >"$RELEASE/$ASSET"
  (cd "$RELEASE" && sha256sum "$ASSET" >SHA256SUMS)
  echo bundle >"$RELEASE/$ASSET.cosign.bundle"
  cp "$WORK/cosign" "$WORK/bin/cosign"
}
# install NAME ARGS...: each NAME is another server.
install() {
  local name="$1"; shift
  PATH="$WORK/bin:$PATH" bash "$ROOT/scripts/install-agent.sh" --version v9.9.9 --supervise none \
    --workdir "$WORK/$name/state" --install-dir "$WORK/$name/bin" "$@" >"$WORK/out" 2>&1
}
refused() {
  local name="$1" why="$2"; shift 2
  ! install "$name" --token t --no-start "$@" || fail "$name was accepted"
  grep -q "$why" "$WORK/out" || fail "$name: another error"
  [[ ! -e "$WORK/$name/bin/norix-agent" ]] || fail "$name: the binary was installed"
  ok "refused: $name"
}
# shellcheck disable=SC1090,SC1091
setting() { (set -a; . "$WORK/$1/state/agent.env"; printenv "$2"); }

new_release
install good --token t --no-start --name node-1 || fail "a good release"
ok "good release"

echo changed >>"$RELEASE/$ASSET"
refused other-content 'checksum mismatch'
printf 'false\n' >"$RELEASE/$ASSET"; (cd "$RELEASE" && sha256sum "$ASSET" >SHA256SUMS)
refused bad-signature 'signature of .* is not valid'
new_release; rm "$RELEASE/$ASSET.cosign.bundle"
refused no-signature 'could not download the signature'
install own-build --token t --no-start --skip-cosign || fail "--skip-cosign"
ok "own build with --skip-cosign"
new_release
refused http-sums 'https:// URL' --sums http://example.com/SHA256SUMS

# An address that does not answer: no binary and no service that starts again and again (#567).
! install far --token t --control-plane http://unreachable:8000 || fail "a panel that does not answer was accepted"
grep -q 'cannot reach the panel' "$WORK/out" || fail "far: another error"
[[ ! -e "$WORK/far/bin/norix-agent" && ! -e "$WORK/far/state/agent.env" ]] || fail "far: something was installed"
ok "refused: a panel that does not answer"

# Without cosign on the server, only the expected cosign is used.
if ! PATH=/usr/bin:/bin command -v cosign >/dev/null; then
  rm "$WORK/bin/cosign"
  refused no-cosign 'could not download cosign'
  cp "$WORK/cosign" "$RELEASE/cosign-linux-$ARCH"
  refused other-cosign 'not the expected one'
  new_release
fi

# Values are kept as they are, and an update keeps the settings of the server.
# shellcheck disable=SC2016
name='a b;$HOME "q" `id` \ '"'x'"
install values --token 't$1' --no-start --name "$name" --control-plane https://panel.example.com || fail "install values"
[[ "$(setting values NORIX_NODE_NAME)" == "$name" ]] || fail "name: $(setting values NORIX_NODE_NAME)"
if command -v systemd-run >/dev/null && systemctl --user is-system-running >/dev/null 2>&1; then
  got="$(systemd-run --user --quiet --pipe --wait -p "EnvironmentFile=$WORK/values/state/agent.env" printenv NORIX_NODE_NAME)"
  [[ "$got" == "$name" ]] || fail "systemd reads the name as: $got"
  ok "systemd reads the same values"
fi
echo 'NORIX_BUILD_CONCURRENCY=1' >>"$WORK/values/state/agent.env"
echo '{}' >"$WORK/values/state/node-state.json"
install values --update --no-start || fail "update"
[[ "$(setting values NORIX_CONTROL_PLANE_URL)" == https://panel.example.com ]] || fail "the update changed the control plane"
[[ "$(setting values NORIX_BUILD_CONCURRENCY)" == 1 ]] || fail "the update removed a setting"
[[ "$(setting values NORIX_NODE_NAME)" == "$name" ]] || fail "the update changed the name"
[[ "$(stat -c %a "$WORK/values/state/agent.env")" == 600 ]] || fail "mode of agent.env"
ok "values and update"

# An old pid file can have the number of another program.
sleep 300 & other=$!
echo "$other" >"$WORK/good/state/norix-agent.pid"
printf '#!/bin/sh\nexec -a norix-agent sleep 60\n' | sed '1s/sh$/bash/' >"$RELEASE/$ASSET"
(cd "$RELEASE" && sha256sum "$ASSET" >SHA256SUMS)
install good --token t --skip-cosign || fail "start"
kill -0 "$other" 2>/dev/null || fail "the installer stopped another program"
first="$(cat "$WORK/good/state/norix-agent.pid")"
install good --token t --skip-cosign || fail "start again"
second="$(cat "$WORK/good/state/norix-agent.pid")"
! kill -0 "$first" 2>/dev/null || fail "the previous agent still runs"
kill "$second"
ok "only the agent is stopped"

# Functions of get-norix.sh. The whole script needs root.
get_norix() { sed -n "/^$1() {/,/^}/p" "$ROOT/scripts/get-norix.sh"; }
eval "$(get_norix url_ip; get_norix keep_bare_port; get_norix public_port)"
[[ "$(url_ip 203.0.113.7)" == 203.0.113.7 && "$(url_ip 2001:db8::1)" == '[2001:db8::1]' ]] || fail "IP addresses"
[[ -z "$(url_ip '<html>error</html>')$(url_ip 'a;id')$(url_ip '')" ]] || fail "accepted something that is not an address"
BARE_ENV="$WORK/bare.env"; echo 'HTTP_ADDR=127.0.0.1:9000' >"$BARE_ENV"
PORT_GIVEN="" NORIX_HTTP_PORT=8000; keep_bare_port
[[ "$NORIX_HTTP_PORT" == 9000 ]] || fail "a new run changes the port to $NORIX_HTTP_PORT"
# shellcheck disable=SC2034 # used by the functions above
PORT_GIVEN=1 NORIX_HTTP_PORT=8001; keep_bare_port
[[ "$NORIX_HTTP_PORT" == 8001 ]] || fail "--port ignored"
printf '%s\n' NORIX_PUBLIC_URL=http://192.0.2.1:9000 NORIX_WEB_ORIGIN=https://panel.example.com >"$WORK/port.env"
public_port "$WORK/port.env" 9000
[[ "$(paste -sd' ' "$WORK/port.env")" == "NORIX_PUBLIC_URL=http://192.0.2.1:8001 NORIX_WEB_ORIGIN=https://panel.example.com" ]] \
  || fail "public address: $(cat "$WORK/port.env")"
for name in find_cosign verify_signature; do
  diff <(get_norix "$name") <(sed -n "/^$name() {/,/^}/p" "$ROOT/scripts/install-agent.sh") \
    || fail "$name is not the same in the two installers"
done
# cosign does not fit in a /tmp that is in memory, and a slow download must not have a time limit (#563).
for script in get-norix.sh install-agent.sh; do
  grep -q 'mktemp -d /var/tmp/' <<<"$(sed -n '/^verify_signature() {/,/^}/p' "$ROOT/scripts/$script")" || fail "$script: cosign goes to /tmp"
  ! grep -- '--max-time [0-9]\{3,\}' "$ROOT/scripts/$script" || fail "$script: a slow download is cut"
done
eval "$(get_norix private_url)"
hostname() { echo "192.168.1.5 172.17.0.1 "; }
NORIX_HTTP_PORT=8000
[[ "$(private_url http://203.0.113.7:8000)" == http://192.168.1.5:8000 ]] || fail "private address behind a router"
[[ -z "$(private_url http://192.168.1.5:8000)$(private_url https://panel.example.com)$(private_url http://127.0.0.1:8000)" ]] \
  || fail "a private address that is not needed"
unset -f hostname
ok "get-norix.sh"
echo "installers: all checks passed"
