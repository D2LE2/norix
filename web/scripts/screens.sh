#!/usr/bin/env bash
# Compares every page of the panel with its saved screenshot (#601). Needs Docker, and "bun install" in web/.
#
#   scripts/screens.sh            what changed; web/screens-report has the images
#   scripts/screens.sh --update   saves the new ones
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
bun run build >/dev/null
version="$(bun -p 'require("@playwright/test/package.json").version')"
args=()
[[ "${1:-}" == --update ]] && args=(--update-snapshots)
exec docker run --rm --init --ipc=host --user "$(id -u):$(id -g)" -e HOME=/tmp -v "$PWD:/web" -w /web \
  "mcr.microsoft.com/playwright:v${version}-noble" npx playwright test -c playwright.screens.config.ts "${args[@]}"
