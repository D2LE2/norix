#!/usr/bin/env bash
set -euo pipefail

CONTROL_PLANE="${NORIX_CONTROL_PLANE_URL:-}"
JOIN_TOKEN="${NORIX_JOIN_TOKEN:-}"
NODE_NAME="${NORIX_NODE_NAME:-}"
INSTALL_DIR="${NORIX_AGENT_INSTALL_DIR:-/usr/local/bin}"
WORKDIR="${NORIX_AGENT_WORKDIR:-/var/lib/norix-agent}"
BUILD_FROM_SOURCE=0
SKIP_VERIFY=0
NO_START=0
FOREGROUND=0
UPDATE_ONLY=0
NORIX_SUPERVISE="${NORIX_SUPERVISE:-auto}"
NORIX_VERSION="${NORIX_VERSION:-}"
NORIX_GITHUB_REPO="${NORIX_GITHUB_REPO:-D2LE2/norix}"
NORIX_SHA256SUMS="${NORIX_SHA256SUMS:-}"
NORIX_AGENT_ASSET_URL="${NORIX_AGENT_ASSET_URL:-}"
NORIX_SKIP_COSIGN="${NORIX_SKIP_COSIGN:-0}"
NORIX_COSIGN_IDENTITY_REGEXP="${NORIX_COSIGN_IDENTITY_REGEXP:-^https://github[.]com/${NORIX_GITHUB_REPO}/[.]github/workflows/release[.]yml@.*}"
NORIX_COSIGN_OIDC_ISSUER="${NORIX_COSIGN_OIDC_ISSUER:-https://token.actions.githubusercontent.com}"
# When piped via curl|bash, BASH_SOURCE may be unset under `set -u`.
REPO_ROOT=""
if [[ -n "${BASH_SOURCE[0]:-}" ]]; then
  REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." 2>/dev/null && pwd || true)"
fi
[[ -n "$REPO_ROOT" && -f "${REPO_ROOT}/VERSION" ]] || REPO_ROOT=""

usage() {
  cat <<'EOF'
Usage: install-agent.sh [options]

Options:
  --control-plane URL   Control plane base URL (default: http://127.0.0.1:8080)
  --token TOKEN         One-time join token from the dashboard
  --name NAME           Node name (default: hostname)
  --workdir PATH        Agent state directory (default: /var/lib/norix-agent)
  --install-dir PATH    Binary install directory (default: /usr/local/bin)
  --from-source         Build with cargo from this repository
  --version TAG         Download release binary for TAG (e.g. v1.0.0-rc.1); verifies SHA256SUMS and the cosign signature
  --update              In-place upgrade: keep the settings of agent.env and the enrollment (join token optional)
  --sums PATH|URL       SHA256SUMS file or https URL (default: GitHub release asset for --version)
  --asset-url URL       Direct URL to norix-agent-linux-{amd64,arm64} binary
  --skip-verify         Skip SHA256SUMS and cosign verification (not recommended)
  --skip-cosign         Skip cosign only (SHA256 still required)
  --supervise MODE      auto|systemd|none (default: auto)
                        auto → systemd when PID 1 is systemd, else nohup (labs/containers)
                        systemd → require systemd unit
                        none → nohup + pid/log under workdir
  --foreground          Run agent in this terminal (exec; blocks). Overrides --supervise.
  --no-start            Install binary + agent.env (+ unit if systemd) without starting
  -h, --help            Show help

Env:
  NORIX_VERSION, NORIX_GITHUB_REPO, NORIX_SHA256SUMS, NORIX_AGENT_ASSET_URL, NORIX_SUPERVISE,
  NORIX_SKIP_COSIGN, NORIX_COSIGN_IDENTITY_REGEXP, NORIX_COSIGN_OIDC_ISSUER

Update (same host, keep enrollment):
  install-agent.sh --update --version v1.0.0-rc.1

Production (3 nodes): see docs/runbooks/BETA1_3NODE_INSTALL.md and deploy/systemd/.
Uninstall: scripts/uninstall-agent.sh
EOF
}

die() { echo "$*" >&2; exit 1; }

warn_missing_container_runtime() {
  if ! PATH="$PATH:/usr/sbin:/sbin" command -v nft >/dev/null 2>&1; then
    echo "note: install the nftables package to limit the internet access of apps" >&2
  fi
  local has_docker=0 has_containerd=0
  if [[ -S /var/run/docker.sock || -S /run/docker.sock ]]; then
    has_docker=1
  fi
  if [[ -S /run/containerd/containerd.sock || -S /var/run/containerd/containerd.sock ]]; then
    has_containerd=1
  fi
  if [[ "$has_docker" -eq 1 || "$has_containerd" -eq 1 ]]; then
    cat >&2 <<'EOF'
NOTE: this agent will use the host Docker/containerd socket to run workloads.
  On a rootful daemon that is effectively host root if the agent is compromised.
  Prefer keeping docker.sock off the control-plane container (Compose default).
  Docs: https://github.com/D2LE2/norix/blob/main/docs/user/docker-socket.md
        https://github.com/D2LE2/norix/blob/main/docs/user/es/docker-socket.md
EOF
    if ! command -v railpack >/dev/null 2>&1; then
      cat >&2 <<'EOF'
NOTE: railpack is not installed — Git deploys without a Dockerfile will fail on this node.
  Optional: curl -sSL https://railpack.com/install.sh | sh
  Docs: https://github.com/D2LE2/norix/blob/main/docs/user/deploying.md
EOF
    fi
    return 0
  fi
  cat >&2 <<'EOF'
WARNING: no Docker or containerd socket found on this host.
  The agent will still enroll and heartbeat, but builds/deploys will not
  schedule here until a container runtime is installed.
  Install Docker on this worker, then restart the agent.
  Docs: https://github.com/D2LE2/norix/blob/main/docs/user/nodes-agents.md
        https://github.com/D2LE2/norix/blob/main/docs/runbooks/BARE_INSTALL.md
        https://github.com/D2LE2/norix/blob/main/docs/user/docker-socket.md
EOF
}

has_working_systemd() {
  command -v systemctl >/dev/null 2>&1 || return 1
  local comm
  comm="$(cat /proc/1/comm 2>/dev/null || true)"
  [[ "$comm" == "systemd" ]] || return 1
  systemctl is-system-running >/dev/null 2>&1 || systemctl is-system-running 2>/dev/null | grep -E 'running|degraded' >/dev/null
}

resolve_supervise() {
  case "$NORIX_SUPERVISE" in
    systemd)
      has_working_systemd || die "systemd requested (--supervise systemd) but PID 1 is not systemd / systemctl is offline.
  On a real VPS this should work. In Docker/lab containers use: --supervise none"
      echo systemd
      ;;
    none)
      echo none
      ;;
    auto)
      if has_working_systemd; then
        echo systemd
      else
        echo none
      fi
      ;;
    *)
      die "invalid --supervise / NORIX_SUPERVISE: $NORIX_SUPERVISE (use auto|systemd|none)"
      ;;
  esac
}

detect_arch() {
  local m
  m="$(uname -m)"
  case "$m" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) die "unsupported architecture: $m" ;;
  esac
}

resolve_version_tag() {
  local v="${NORIX_VERSION}"
  if [[ -z "$v" && -f "${REPO_ROOT}/VERSION" ]]; then
    v="$(tr -d '[:space:]' <"${REPO_ROOT}/VERSION")"
  fi
  # When installed via curl|bash there is no local VERSION — pin to published beta.
  if [[ -z "$v" ]]; then
    v="v1.0.0-rc.1"
  fi
  case "$v" in
    v*) echo "$v" ;;
    *) echo "v${v}" ;;
  esac
}

fetch_to() {
  local url="$1" dest="$2"
  command -v curl >/dev/null 2>&1 || die "curl is required to download release assets"
  curl -fsSL "$url" -o "$dest"
}

# Only https, also after a redirect: what this downloads decides if the rest can be trusted.
download() {
  command -v curl >/dev/null 2>&1 || die "curl is required to download release assets"
  curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 15 --speed-limit 1024 --speed-time 60 --retry 5 --retry-delay 2 -o "$2" "$1"
}

verify_agent_checksum() {
  local binary_path="$1" asset_name="$2"
  [[ "$SKIP_VERIFY" -eq 1 ]] && return 0
  command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required for release verification (or pass --skip-verify)"

  local tmp line want got
  tmp="$(mktemp)"
  if [[ -n "${NORIX_SHA256SUMS}" && -f "${NORIX_SHA256SUMS}" ]]; then
    cp "${NORIX_SHA256SUMS}" "$tmp"
  elif [[ -n "${NORIX_SHA256SUMS}" && "${NORIX_SHA256SUMS}" == https://* ]]; then
    download "${NORIX_SHA256SUMS}" "$tmp"
  elif [[ -n "${NORIX_SHA256SUMS}" ]]; then
    die "--sums must be a file that exists or an https:// URL: ${NORIX_SHA256SUMS}"
  else
    local tag
    tag="$(resolve_version_tag)"
    download "https://github.com/${NORIX_GITHUB_REPO}/releases/download/${tag}/SHA256SUMS" "$tmp"
  fi

  line="$(grep -E "  ${asset_name}\$" "$tmp" || true)"
  want="${line%% *}"
  got="$(sha256sum "$binary_path" | awk '{print $1}')"
  rm -f "$tmp"
  [[ -n "$line" ]] || die "SHA256SUMS has no entry for ${asset_name}"
  [[ "$got" == "$want" ]] || die "checksum mismatch for ${asset_name}: got=${got} want=${want}"
  echo "verified ${asset_name} sha256=${got}"
}

# Prints the path of cosign: the installed one, or a fixed version whose hash is in this script.
# Almost no server has cosign, and without it the signature could not be checked (#378).
COSIGN_VERSION=v3.1.7
find_cosign() {
  local dir="$1" arch want
  if command -v cosign; then return 0; fi
  arch="$(detect_arch)" || return 1
  case "$arch" in
    amd64) want=51c91de4d1a42872db0067b48518175e8cb08f6c1d53c21bdc8cb1c552f53afe ;;
    arm64) want=c84ae4e7cf6e53144927a255cc74f160d737d916332d2e78eec681ec33b90977 ;;
  esac
  echo "downloading cosign ${COSIGN_VERSION} to check the signature (about 150 MB, removed at the end)" >&2
  download "https://github.com/sigstore/cosign/releases/download/${COSIGN_VERSION}/cosign-linux-${arch}" "$dir/cosign" \
    || die "could not download cosign. Try again, or install it: https://docs.sigstore.dev/cosign/system_config/installation/"
  echo "${want}  ${dir}/cosign" | sha256sum -c --status - || die "the cosign that was downloaded is not the expected one: not using it"
  chmod 700 "$dir/cosign"
  printf '%s\n' "$dir/cosign"
}

# Every release is signed, so a signature that cannot be downloaded is an error, not a reason to go on.
verify_signature() {
  local file="$1" asset_name="$2" bundle_url="$3" dir cosign
  # cosign is big, and /tmp can be in memory: Debian 13 gives it half of the RAM (#563).
  dir="$(mktemp -d /var/tmp/norix.XXXXXX)"
  if ! download "$bundle_url" "$dir/bundle"; then
    rm -rf "$dir"
    die "could not download the signature of ${asset_name}: ${bundle_url}
  Try again. For your own builds, which have no signature, use NORIX_SKIP_COSIGN=1."
  fi
  cosign="$(find_cosign "$dir")" || { rm -rf "$dir"; exit 1; }
  if ! HOME="$dir" "$cosign" verify-blob \
    --bundle "$dir/bundle" \
    --certificate-identity-regexp "${NORIX_COSIGN_IDENTITY_REGEXP}" \
    --certificate-oidc-issuer "${NORIX_COSIGN_OIDC_ISSUER}" \
    "$file" >&2; then
    rm -rf "$dir"
    die "the signature of ${asset_name} is not valid: refusing to install"
  fi
  rm -rf "$dir"
}

verify_agent_cosign() {
  local binary_path="$1" asset_name="$2" tag
  [[ "$SKIP_VERIFY" -eq 1 ]] && return 0
  if [[ "${NORIX_SKIP_COSIGN}" == "1" ]]; then
    echo "warn: skipping cosign verification (NORIX_SKIP_COSIGN=1 / --skip-cosign)" >&2
    return 0
  fi
  tag="$(resolve_version_tag)"
  verify_signature "$binary_path" "$asset_name" \
    "https://github.com/${NORIX_GITHUB_REPO}/releases/download/${tag}/${asset_name}.cosign.bundle"
  echo "verified ${asset_name} cosign OK"
}

download_release_agent() {
  local arch asset_name url dest
  arch="$(detect_arch)"
  asset_name="norix-agent-linux-${arch}"
  dest="$(mktemp /var/tmp/norix.XXXXXX)"
  if [[ -n "${NORIX_AGENT_ASSET_URL}" ]]; then
    url="${NORIX_AGENT_ASSET_URL}"
  else
    local tag
    tag="$(resolve_version_tag)"
    url="https://github.com/${NORIX_GITHUB_REPO}/releases/download/${tag}/${asset_name}"
  fi
  echo "downloading ${url}"
  fetch_to "$url" "$dest"
  verify_agent_checksum "$dest" "$asset_name"
  verify_agent_cosign "$dest" "$asset_name"
  install -m 0755 "$dest" "$INSTALL_DIR/norix-agent"
  rm -f "$dest"
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --control-plane) CONTROL_PLANE="$2"; shift 2 ;;
    --token) JOIN_TOKEN="$2"; shift 2 ;;
    --name) NODE_NAME="$2"; shift 2 ;;
    --workdir) WORKDIR="$2"; shift 2 ;;
    --install-dir) INSTALL_DIR="$2"; shift 2 ;;
    --from-source) BUILD_FROM_SOURCE=1; shift ;;
    --version) NORIX_VERSION="$2"; shift 2 ;;
    --update) UPDATE_ONLY=1; shift ;;
    --sums) NORIX_SHA256SUMS="$2"; shift 2 ;;
    --asset-url) NORIX_AGENT_ASSET_URL="$2"; shift 2 ;;
    --skip-verify) SKIP_VERIFY=1; shift ;;
    --skip-cosign) NORIX_SKIP_COSIGN=1; shift ;;
    --supervise)
      NORIX_SUPERVISE="${2:-}"
      [[ -n "$NORIX_SUPERVISE" ]] || die "--supervise requires auto|systemd|none"
      shift 2
      ;;
    --supervise=*)
      NORIX_SUPERVISE="${1#--supervise=}"
      shift
      ;;
    --foreground) FOREGROUND=1; shift ;;
    --no-start) NO_START=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage; exit 1 ;;
  esac
done

case "$NORIX_SUPERVISE" in
  auto|systemd|none) ;;
  *) die "invalid --supervise / NORIX_SUPERVISE: $NORIX_SUPERVISE (use auto|systemd|none)" ;;
esac

# These paths go into the systemd unit.
for path in "$WORKDIR" "$INSTALL_DIR"; do
  [[ "$path" =~ ^/[A-Za-z0-9._/@+-]+$ ]] || die "not a valid absolute path: $path"
done
[[ -d "$WORKDIR" ]] || install -d -m 700 "$WORKDIR"
if [[ "$WORKDIR" == "/var/lib/norix-agent" ]]; then chmod 700 "$WORKDIR"; fi
mkdir -p "$INSTALL_DIR"

# --update: reuse existing enrollment/env; join token optional.
if [[ "$UPDATE_ONLY" -eq 1 ]]; then
  cli_version="${NORIX_VERSION}"
  cli_cp="${CONTROL_PLANE}"
  cli_token="${JOIN_TOKEN}"
  cli_name="${NODE_NAME}"
  if [[ -f "$WORKDIR/agent.env" ]]; then
    set -a
    # shellcheck disable=SC1090
    source "$WORKDIR/agent.env"
    set +a
  fi
  # CLI / outer env wins over agent.env for pin + overrides. The default address must not win: the
  # agent would lose its control plane.
  NORIX_VERSION="${cli_version:-${NORIX_VERSION:-}}"
  CONTROL_PLANE="${cli_cp:-${NORIX_CONTROL_PLANE_URL:-$CONTROL_PLANE}}"
  JOIN_TOKEN="${cli_token:-${NORIX_JOIN_TOKEN:-$JOIN_TOKEN}}"
  NODE_NAME="${cli_name:-${NORIX_NODE_NAME:-$NODE_NAME}}"
  [[ -f "$WORKDIR/node-state.json" ]] || die "--update requires $WORKDIR/node-state.json (enrolled agent)"
  if [[ -z "${NORIX_VERSION}" && -z "${NORIX_AGENT_ASSET_URL}" ]]; then
    die "--update requires --version TAG (or NORIX_VERSION / --asset-url)"
  fi
  echo "in-place agent update → ${NORIX_VERSION:-asset-url}"
fi

if [[ -z "$JOIN_TOKEN" && "$UPDATE_ONLY" -eq 0 ]]; then
  echo "join token required (--token or NORIX_JOIN_TOKEN)" >&2
  exit 1
fi

CONTROL_PLANE="${CONTROL_PLANE:-http://127.0.0.1:8080}"

if [[ -z "$NODE_NAME" ]]; then
  NODE_NAME="$(hostname -s 2>/dev/null || hostname)"
fi

# Without this check the service starts, fails and starts again, and the reason is only in its log (#567).
# Any answer is enough. With https, the certificate and the client certificate are for the agent to check.
check_control_plane() {
  local code=0
  command -v curl >/dev/null 2>&1 || return 0
  curl -sSk --connect-timeout 10 --max-time 20 -o /dev/null "${CONTROL_PLANE%/}/healthz" || code=$?
  case "$CONTROL_PLANE:$code" in
    *:0) return 0 ;;
    https:*:5|https:*:6|https:*:7|https:*:28|http:*) ;;
    *) return 0 ;;
  esac
  die "this server cannot reach the panel at ${CONTROL_PLANE}. Nothing was installed.
  If both are on the same private network, use the private address of the panel: --control-plane http://PRIVATE_IP:PORT
  If not, open the port of the panel in its firewall. The join token was not used."
}
if [[ "$UPDATE_ONLY" -eq 0 && "$NO_START" -eq 0 ]]; then check_control_plane; fi

# Placeholder token for env file rewrite on update when token was one-time consumed.
if [[ -z "$JOIN_TOKEN" && "$UPDATE_ONLY" -eq 1 ]]; then
  JOIN_TOKEN="already-enrolled"
fi

if [[ "$BUILD_FROM_SOURCE" -eq 1 ]]; then
  if ! command -v cargo >/dev/null 2>&1; then
    echo "cargo is required for --from-source" >&2
    exit 1
  fi
  echo "building norix-agent from source..."
  # Without rustup or musl, the agent works and does not offer micro-VMs.
  guest="$("$REPO_ROOT/scripts/microvm/build-guest.sh" || true)"
  (cd "$REPO_ROOT/agent" && NORIX_GUEST_BIN="$guest" cargo build --release)
  install -m 0755 "$REPO_ROOT/agent/target/release/norix-agent" "$INSTALL_DIR/norix-agent"
elif [[ -n "${NORIX_VERSION}" || -n "${NORIX_AGENT_ASSET_URL}" ]]; then
  download_release_agent
elif [[ -x "$REPO_ROOT/agent/target/release/norix-agent" ]]; then
  install -m 0755 "$REPO_ROOT/agent/target/release/norix-agent" "$INSTALL_DIR/norix-agent"
else
  # Default one-click path: download release binary from GitHub (no local cargo).
  NORIX_VERSION="$(resolve_version_tag)"
  echo "no local agent binary; downloading release ${NORIX_VERSION}…"
  download_release_agent
fi

AGENT_VER_LINE=""
if [[ -n "${NORIX_VERSION:-}" ]]; then
  AGENT_VER_LINE="NORIX_AGENT_VERSION=${NORIX_VERSION#v}"
elif [[ -x "$INSTALL_DIR/norix-agent" ]]; then
  # Best-effort: leave unset → binary reports CARGO_PKG_VERSION.
  AGENT_VER_LINE=""
fi
# Double quotes with these escapes mean the same to systemd and to bash.
env_line() {
  local value="$2"
  [[ "$value" != *$'\n'* ]] || die "$1 cannot have more than one line"
  value="${value//\\/\\\\}"
  value="${value//\"/\\\"}"
  value="${value//\$/\\\$}"
  value="${value//\`/\\\`}"
  printf '%s="%s"\n' "$1" "$value"
}
new_env="$(mktemp "$WORKDIR/agent.env.XXXXXX")"   # mktemp creates it with mode 600
{
  env_line NORIX_CONTROL_PLANE_URL "$CONTROL_PLANE"
  env_line NORIX_JOIN_TOKEN "$JOIN_TOKEN"
  env_line NORIX_NODE_NAME "$NODE_NAME"
  env_line NORIX_AGENT_WORKDIR "$WORKDIR"
  if [[ -n "$AGENT_VER_LINE" ]]; then echo "$AGENT_VER_LINE"; fi
  # The other settings belong to the operator.
  if [[ -f "$WORKDIR/agent.env" ]]; then
    grep -vE '^(NORIX_(CONTROL_PLANE_URL|JOIN_TOKEN|NODE_NAME|AGENT_WORKDIR|AGENT_VERSION)=|$)' "$WORKDIR/agent.env" || true
  else
    echo "NORIX_HEARTBEAT_SECS=10"
    echo "NORIX_AGENT_LOG_LEVEL=info"
  fi
} >"$new_env"
mv -f "$new_env" "$WORKDIR/agent.env"

AGENT_BIN="$INSTALL_DIR/norix-agent"
AGENT_ENV="$WORKDIR/agent.env"
AGENT_LOG="$WORKDIR/norix-agent.log"
AGENT_PID="$WORKDIR/norix-agent.pid"
UNIT_PATH="/etc/systemd/system/norix-agent.service"

echo "installed $AGENT_BIN"
echo "state dir: $WORKDIR"
echo "env file: $AGENT_ENV"
warn_missing_container_runtime

install_agent_unit() {
  local unit_src=""
  if [[ -n "$REPO_ROOT" && -f "$REPO_ROOT/deploy/systemd/norix-agent.service" ]]; then
    unit_src="$REPO_ROOT/deploy/systemd/norix-agent.service"
  fi
  if [[ -n "$unit_src" ]]; then
    cp "$unit_src" "$UNIT_PATH"
  else
    # curl|bash path: embed the same unit as deploy/systemd/norix-agent.service
    cat >"$UNIT_PATH" <<EOF
[Unit]
Description=Norix node agent
Documentation=https://github.com/${NORIX_GITHUB_REPO}
After=network-online.target docker.service containerd.service
Wants=network-online.target docker.service

[Service]
Type=simple
User=root
WorkingDirectory=${WORKDIR}
EnvironmentFile=-${AGENT_ENV}
ExecStart=${AGENT_BIN}
Restart=on-failure
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
  fi
  # Keep EnvironmentFile / WorkingDirectory aligned with this install.
  if grep -q '^WorkingDirectory=' "$UNIT_PATH"; then
    sed -i "s|^WorkingDirectory=.*|WorkingDirectory=${WORKDIR}|" "$UNIT_PATH"
  fi
  if grep -q '^EnvironmentFile=' "$UNIT_PATH"; then
    sed -i "s|^EnvironmentFile=.*|EnvironmentFile=-${AGENT_ENV}|" "$UNIT_PATH"
  fi
  if grep -q '^ExecStart=' "$UNIT_PATH"; then
    sed -i "s|^ExecStart=.*|ExecStart=${AGENT_BIN}|" "$UNIT_PATH"
  fi
  systemctl daemon-reload
}

# is_ours PID NAME: a pid file can be old, and its number can now be another program.
is_ours() {
  local argv0=""
  [[ "$1" =~ ^[0-9]+$ ]] || return 1
  IFS= read -r -d '' argv0 2>/dev/null <"/proc/$1/cmdline" || true
  [[ "${argv0##*/}" == "$2" ]]
}

stop_agent_none_if_running() {
  if [[ -f "$AGENT_PID" ]]; then
    local old
    old="$(cat "$AGENT_PID" 2>/dev/null || true)"
    if is_ours "$old" norix-agent; then
      echo "stopping previous norix-agent PID $old"
      kill "$old" 2>/dev/null || true
      sleep 1
      kill -9 "$old" 2>/dev/null || true
    fi
    rm -f "$AGENT_PID"
  fi
}

start_agent_systemd() {
  install_agent_unit
  systemctl enable norix-agent
  # restart (not enable --now) so --update / re-runs actually load the new binary.
  systemctl restart norix-agent
  echo "norix-agent supervised by systemd (norix-agent.service)"
  systemctl --no-pager --full status norix-agent || true
}

start_agent_none() {
  stop_agent_none_if_running
  [[ -x "$AGENT_BIN" ]] || die "missing $AGENT_BIN"
  [[ -f "$AGENT_ENV" ]] || die "missing $AGENT_ENV"
  touch "$AGENT_LOG"
  echo "starting norix-agent under nohup (--supervise none)"
  set -a
  # shellcheck disable=SC1090
  source "$AGENT_ENV"
  set +a
  nohup "$AGENT_BIN" >>"$AGENT_LOG" 2>&1 &
  echo $! >"$AGENT_PID"
  chmod 644 "$AGENT_PID" 2>/dev/null || true
  sleep 1
  local pid stat
  pid="$(cat "$AGENT_PID" 2>/dev/null || true)"
  [[ -n "$pid" ]] || die "norix-agent failed to start (no PID) — see $AGENT_LOG"
  stat="$(ps -o stat= -p "$pid" 2>/dev/null | tr -d ' ' || true)"
  if [[ -z "$stat" || "$stat" == *Z* ]] || ! kill -0 "$pid" 2>/dev/null; then
    echo "last log lines ($AGENT_LOG):" >&2
    tail -n 40 "$AGENT_LOG" 2>/dev/null || true
    die "norix-agent exited immediately — see $AGENT_LOG"
  fi
  echo "norix-agent running (PID ${pid}, log ${AGENT_LOG})"
}

if [[ "$FOREGROUND" -eq 1 ]]; then
  if [[ "$NO_START" -eq 1 ]]; then
    die "--foreground and --no-start cannot be combined"
  fi
  echo "starting agent (foreground)..."
  set -a
  # shellcheck disable=SC1090
  source "$AGENT_ENV"
  set +a
  exec "$AGENT_BIN"
fi

SUPERVISE_MODE="$(resolve_supervise)"

if [[ "$NO_START" -eq 1 ]]; then
  case "$SUPERVISE_MODE" in
    systemd)
      install_agent_unit
      echo "(--no-start) unit installed at $UNIT_PATH"
      echo "  systemctl enable --now norix-agent"
      ;;
    none)
      echo "(--no-start) start later with:"
      echo "  set -a && . $AGENT_ENV && set +a"
      echo "  nohup $AGENT_BIN >>$AGENT_LOG 2>&1 & echo \$! >$AGENT_PID"
      ;;
  esac
  exit 0
fi

case "$SUPERVISE_MODE" in
  systemd) start_agent_systemd ;;
  none) start_agent_none ;;
  *) die "internal: unknown SUPERVISE_MODE=$SUPERVISE_MODE" ;;
esac
