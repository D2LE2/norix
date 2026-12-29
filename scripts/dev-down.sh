#!/usr/bin/env bash
# Stop the local Norix lab containers started by scripts/dev-up.sh.
# Does not touch host CP / UI / agent processes.
#
# Usage:
#   ./scripts/dev-down.sh           # stop containers, keep volumes
#   ./scripts/dev-down.sh --volumes # also wipe postgres/registry/caddy data
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

COMPOSE_FILE="deploy/norix/docker-compose.yml"
ENV_FILE=".env"
WIPE=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --volumes|-v) WIPE=1; shift ;;
    -h|--help)
      cat <<'EOF'
Stop the local Norix lab containers started by scripts/dev-up.sh.
Does not touch host CP / UI / agent processes.

Usage:
  ./scripts/dev-down.sh           # stop containers, keep volumes
  ./scripts/dev-down.sh --volumes # also wipe postgres/registry/caddy data
EOF
      exit 0
      ;;
    *) echo "error: unknown flag: $1" >&2; exit 2 ;;
  esac
done

[[ -f "$ENV_FILE" ]] || ENV_FILE=".env.example"

compose() {
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

# Include registry profile so compose knows the service even if it was started with --profile.
if [[ "$WIPE" -eq 1 ]]; then
  compose --profile registry down -v
  echo "lab stopped; volumes removed"
else
  compose --profile registry down
  echo "lab stopped; volumes kept (use --volumes to wipe)"
fi
