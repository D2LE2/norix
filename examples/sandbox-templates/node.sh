#!/bin/sh
# Node with TypeScript. sh node.sh <project-id>
exec norix sandbox template build --project "$1" --name node-tools --from node \
  --memory-mb 1024 --disk-mb 2048 --allow @node \
  --run "npm install --global --no-fund --no-audit typescript tsx" \
  --run "tsc --version && echo 'console.log(6 * 7 as number)' > /tmp/a.ts && tsx /tmp/a.ts && rm /tmp/a.ts"
