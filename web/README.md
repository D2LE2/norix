# Norix web dashboard

Vite + React 19 control-plane UI.

## Design system (shadcn/ui)

Foundation for epic [#172](https://github.com/xiron902224/norix/issues/172) / [#173](https://github.com/xiron902224/norix/issues/173):

- Tailwind CSS v4 (`@tailwindcss/vite`) + semantic tokens in `src/index.css`
- `components.json` — style `radix-nova`, icons `lucide`
- Primitives under `src/components/ui/` (button, card, badge, separator, skeleton, sonner, tooltip)
- `cn` helper: `src/lib/utils.ts`

**Rule:** new UI should use `@/components/ui/*`. Legacy `src/shared/ui/*` and `App.css` stay until each page migrates (follow-up issues #175+).

**App shell (#174):** `DashboardShell` + `AppSidebar` use shadcn `SidebarProvider` (icon collapse, mobile Sheet), breadcrumbs, and user `DropdownMenu`.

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

Proxy: `/api`, `/healthz`, `/status` → `http://127.0.0.1:8080`.
