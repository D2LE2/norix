set -e
npm i -g "$(node -p 'require("./web/package.json").packageManager.split("+")[0]')" >/dev/null
(cd web && bun install --frozen-lockfile >/dev/null)
web/scripts/screens.sh --update | tail -30
git add -A web/screens/images
git diff --cached --stat
echo '@@@PATCH'; git diff --cached --binary | gzip -9 | base64 -w 180; echo '@@@END'
