# Norix web dashboard

Vite + React 19 control-plane UI.

## Design system (shadcn/ui)

Foundation for epic [#172](https://github.com/D2LE2/norix/issues/172) / [#173](https://github.com/D2LE2/norix/issues/173):

- Tailwind CSS v4 (`@tailwindcss/vite`) + semantic tokens in `src/index.css`
- `components.json` — style `radix-nova`, icons `lucide`
- Primitives: see [`src/components/ui/`](./src/components/ui/)
- `cn` helper: `src/lib/utils.ts`

**Rule:** new UI should use `@/components/ui/*`. Legacy `src/shared/ui/*` and `App.css` stay until the remaining pages migrate.

**App shell (#174):** `DashboardShell` + `AppSidebar` use shadcn `SidebarProvider` (icon collapse, mobile Sheet), breadcrumbs, and user `DropdownMenu`.

**Shared patterns (#181):**
- Status → Badge: `src/shared/ui/status-badge.ts` (`statusBadgeVariant`) — used by Overview, Projects, Nodes
- Toasts: global `<Toaster />` in `main.tsx` (Sonner)
- Empty / Skeleton: prefer `@/components/ui/empty` + `skeleton` inside Card content
- Command palette: `CommandPalette` — **Ctrl/Cmd+K** (or header search) jumps to sidebar routes

**A11y (#182):** skip link to `#main-content`, `prefers-reduced-motion` in `index.css`, dark-mode `select/option` contrast, green `--sidebar-primary`.

### CLI note

Prefer the **local** binary (npx cache may break on some Node versions):

```bash
cd web
./node_modules/.bin/shadcn add dialog
```

### Dev

```bash
npm install
npm run dev -- --host 127.0.0.1 --port 5173
```

The dev server proxies `/api` (including WebSockets, used by the web shell), `/auth`, `/healthz` and `/status` to `http://127.0.0.1:8080` (see [`vite.config.ts`](./vite.config.ts)).

### Browser tests

`test/smoke/browser.sh` (from the root of the repository) builds Norix, starts it with a disposable database and a real agent, and runs the Playwright tests of `e2e/`: create, deploy, open, assign a domain and delete an application, sign-in, 2FA, and the errors of each delete. CI runs it on every change (#314).

```bash
cd web && npm ci && npx playwright install chromium && cd ..
test/smoke/browser.sh                      # everything, about 5 minutes
test/smoke/browser.sh lifecycle -g UI      # one test; the arguments go to playwright
npx --prefix web playwright show-trace web/test-results/<test>/trace.zip   # what happened, step by step
```

It needs Docker, Go, Rust, `jq`, `curl` and `openssl`, and only removes the containers that it creates.
