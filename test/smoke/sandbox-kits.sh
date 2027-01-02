#!/usr/bin/env bash
# The kits of the sandboxes (#439, #440, #493) with their real programs: a browser, a desktop and servers of tools.
# The sandboxes of the tests have no internet, so each kit is an image with its own steps, in a registry of this script.
# It needs the same as sandboxes.sh. NORIX_SMOKE_KITS has the ones to try.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
export NORIX_SMOKE_KITS="${NORIX_SMOKE_KITS:-browser desktop mcp-files mcp-fetch}"
REGISTRY="norix-smoke-kits-$$" PORT="${REGISTRY_PORT:-17442}" WORK="$(mktemp -d)"
cleanup() { docker rm -fv "$REGISTRY" >/dev/null 2>&1 || true; rm -rf "$WORK"; }
trap cleanup EXIT
docker run -d --name "$REGISTRY" -p "127.0.0.1:${PORT}:5000" registry:3 >/dev/null
mkdir "$WORK/kits"
for kit in $NORIX_SMOKE_KITS; do
  source="$ROOT/control-plane/internal/sandboxkits/kits/$kit.yaml" image="127.0.0.1:${PORT}/kit-$kit:latest"
  [[ -f "$source" ]] || continue
  mkdir -p "$WORK/$kit"
  # ${KITS_BUILD_ENV:-} is for a computer behind a proxy: lines of a Dockerfile.
  python3 - "$source" "$WORK/$kit/Dockerfile" "$WORK/kits/$kit.yaml" "$image" <<'PYTHON'
import json, os, sys, yaml
source, dockerfile, target, image = sys.argv[1:]
kit = yaml.safe_load(open(source))
with open(dockerfile, "w") as out:
    print("FROM", kit["image"], file=out)
    print(os.environ.get("KITS_BUILD_ENV", ""), file=out)
    for step in kit["steps"]:
        print("RUN", json.dumps(["sh", "-c", step]), file=out)
kit["image"], kit["steps"] = image, []
json.dump(kit, open(target, "w"))
PYTHON
  # shellcheck disable=SC2086
  docker build -q ${KITS_BUILD_ARGS:-} -t "$image" "$WORK/$kit" >/dev/null
  docker push -q "$image" >/dev/null
  echo "[kits] $kit: $(docker image inspect -f '{{.Size}}' "$image" | numfmt --to=iec)"
done
export NORIX_SANDBOX_KITS_DIR="$WORK/kits" NORIX_SMOKE_SHOTS="$WORK" RUN=TestLiveSandboxKits ONLY_LIVE=1
"$ROOT/test/smoke/sandboxes.sh"
