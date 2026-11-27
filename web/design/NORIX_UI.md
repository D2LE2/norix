# Norix UI — design language (rc.1)

Source of truth for the dashboard redesign (issues #295–#331, #380). Every page
and shared component follows this file. When you change a shared value, change
it here in the same commit.

## 1. Direction

Norix is an operator console for a self-hosted PaaS: people come here to see
what runs where, ship a change, and fix what broke. The data is the hero.

- **Organisation borrowed from Coolify v4.3+** (the part users love): a compact
  icon-tile sidebar with grouped sections, a search field at the top, the user
  menu at the bottom, a collapse toggle that remembers its state, and a
  **contextual resource menu**: on an application, database, node, domain or
  project page the sidebar swaps the main menu for that resource's menu
  (`‹ Projects` back row); the main menu then starts with a `my-app ›` row that
  reopens it. Resource identity, status and the primary action (split button)
  live in the top bar, not in a big in-page heading.
- **Patterns borrowed from the market** (see `docs/archive` benchmark notes):
  Vercel deployment rows (status dot + commit + branch + author + duration),
  Render's explicit deploy menu (redeploy, without cache, restart, cancel),
  Railway's raw `.env` editor and ⌘K palette with `g`+letter shortcuts,
  Heroku's release history mixing deploys and config changes, Komodo's audit
  trail, Fly's metrics tab. Destructive actions ask to type the resource name.
- **Identity stays Norix**: chlorophyll green, a forest-black sidebar, neutral
  graphite canvas. Never Coolify purple, never cream/terracotta.

## 2. Tokens (see `src/index.css`)

| Token | Dark | Light | Use |
|---|---|---|---|
| `--nx-canvas` / `--background` | `#0f1110` | `#f5f6f5` | page |
| `--nx-sidebar` | `#0b1410` | `#eef2ef` | sidebar column + logo cell |
| `--nx-card-outer` | `#0b0c0c` | `#eef0ee` | card outer box, table header |
| `--nx-well` / `--card` | `#161917` | `#ffffff` | card well, table rows |
| `--nx-fg` | `#eceeed` | `#151917` | primary text |
| `--nx-fg-dim` | `#b3bab5` | `#454d48` | secondary text |
| `--nx-fg-faint` | `#858d88` | `#626a65` | meta (AA ≥ 4.5:1 on canvas) |
| `--nx-brand` | `#2f9d5c` | `#1f7f47` | primary fill, active tile |
| `--nx-brand-edge` | `#1b6a3c` | `#155c33` | 2px depth edge |
| `--nx-brand-text` | `#7fd9a3` | `#1a6e3d` | green text/icons |
| `--nx-ok / warn / err / info` | `#4cc47f / #e2b54b / #f07167 / #6fa8ef` | darker variants | status dots |

Type: Geist Variable (UI), Geist Mono only for IDs, commits, logs, code.
Scale: 11 meta · 12 badges · 13 nav, buttons, cells · 14 inputs · 24 page title.
Weights 500 labels / 600 titles. Sentence case; no uppercase eyebrows except
sidebar section labels.

Sizes: controls 32px · nav rows 36px with a 30px tile · table header 40px,
rows 48px · radius 6 (menu options) / 8 (controls, wells, tiles) / 12 (cards).
Motion: 80ms lift/press, 120ms colour, 150ms row hover. `prefers-reduced-motion`
kills all of it.

## 3. Shell

```
┌──────────────┬───────────────────────────────────────────────────────────┐
│ ● norix v1.0 │ Projects / shop / api        ● Running   [Links] [Deploy▾]│  48px top bar
├──────────────┼───────────────────────────────────────────────────────────┤
│ [⌕ Search ⌘K]│                                                           │
│ ▣ Dashboard  │  Page title (24px)                       [Primary action] │
│ ▣ Projects   │  13px summary                                             │
│ INFRA        │  ┌ card ───────────────────────────────────────────────┐ │
│ ▣ Nodes  2/3 │  │ title row                                  actions │ │
│ ▣ Networks   │  │ ┌ well ─────────────────────────────────────────┐ │ │
│ ▣ Domains    │  │ │ table / form                                  │ │ │
│ DATA         │  │ └──────────────────────────────────────────────┘ │ │
│ …            │  └─────────────────────────────────────────────────────┘ │
│ ◉ user  ⇤    │                                                           │
└──────────────┴───────────────────────────────────────────────────────────┘
```

- Sidebar 224px / 64px collapsed (`Ctrl/⌘+B`), state in `localStorage`.
- Groups: (none) Dashboard, Projects · **Infrastructure** Nodes, Networks,
  Domains · **Data** Databases, Backups · **Platform** Services, Previews,
  Sandboxes, Runtimes · **Observe** Observability · **Organization** Team &
  access, Notifications.
- Below 1024px: sticky 56px mobile bar (logo tile, page title, search, user,
  menu button) and the sidebar becomes a right-side drawer.
- Resource pages call `useResourceChrome({...})` to register: title, status,
  actions (top bar HUD from `xl`, in-flow header below), and the resource menu
  (sidebar). Never add a second tab row for main destinations.

## 4. Components (`src/shared/ui`)

- `PageHeader` — 24px title, 13px faint summary, actions right; stacks on mobile.
- `LayerCard` — outer box (12px, 6px padding) + title row + `well` (8px). `flush`
  for tables. Keep one collection per card: toolbar, table, pagination.
- `StatusBadge` — bare: 6px dot + text, no pill. Pulsing dot while busy.
  Colour is never the only signal: the text always says the state.
- `DataTable` (`nx-table` classes) — 40px header, 48px rows, row action at the
  far right; under 640px rows become stacked cards using `data-label`.
- `ResourceEmpty` — icon tile 44px, 14px title, 13px description (max 28rem),
  one primary action. No dashed border inside a card.
- `ConfirmDestructiveDialog` — consequences listed, type-to-confirm name,
  destructive button disabled until it matches; focus starts on the input.
- `SplitAction` — main state-dependent action + caret menu; Stop/Delete last in
  error colour.
- `ResourceWorkspace` — 210px grouped settings sub-nav + content (from `xl`);
  wrapped link grid above content below `xl`.
- Toasts (sonner): compact, 4s, say what happened with the same verb as the
  button ("Deployed", "Deleted"), link to the affected resource when useful.

## 5. Rules

1. One primary button per area. Other actions neutral, destructive in red text.
2. Every list has loading (skeleton rows), empty (`ResourceEmpty`), and error
   (`Alert` with what failed and a Retry) states.
3. All user-visible copy goes through `t()`; keys live in the feature's
   `i18n.ts` (EN + ES) and are merged in `shared/i18n/messages.ts`.
4. Keyboard: every action reachable, visible focus ring (2px brand), dialogs
   trap focus and return it, `aria-live="polite"` on deploy status and logs.
5. Usable at 375px: no horizontal page scroll; tables stack.
6. Routes are lazy (`React.lazy`) so login never downloads xterm or recharts.

## 6. Coolify behaviour reference (verified on a live Coolify v4.7.9, 2026-11-26)

Reference screenshots: `~/.claude/jobs/6a119292/tmp/shots/coolify/*.png` (local only).

### Which pages swap the sidebar

| Page | Sidebar | Top bar |
|---|---|---|
| Dashboard, Projects list, Project, Environment, project/env settings | **Main menu** (current family tile active, e.g. Projects) | crumbs with ⌃⌄ switchers |
| Application / service / database / node / domain detail | **Resource menu** replaces main menu; back row `‹ Dashboard` (chevron left, label centred). Pressing it shows the main menu headed by a filled `my-app ›` row that reopens the resource menu (no page load). | crumbs `Projects / project ⌃⌄ / env ⌃⌄ / app ⌃⌄`, `● Running` status, deploy activity, `Links ▾`, split primary `Redeploy ▾` |
| Settings families (Team & access, Notifications, Shared variables, Settings) | **Family menu**; back row shows the family name (`‹ Shared variables`) | crumb `Org / Family` |

In Norix: `/projects/:projectId/workloads/:workloadId/:section?`, `/databases/:id/:section?`,
`/nodes/:id/:section?`, `/domains/:id/:section?`, `/access/:section?`, `/settings/:section`.
Create flows are **pages**, not modals (Coolify): `/projects/:projectId/new` (“Choose a
resource” with Applications / Databases / Services rows + Configure), then
`/projects/:projectId/new/application?source=git|image|compose`. Project general
shows a Coolify-style resource table (icon + name + subtitle · Type · Status ·
Endpoint · Node) with Shared variables + New resource in the header.
Every menu entry is a real route; no in-page tab strip duplicates it. Long pages put
anchors as `children` under their menu item (Coolify "General → Application details,
Access, Build & deploy").

Application menu (Norix):
1. General (children: Details, Source, Build & deploy) · Domains · Environment variables · Storage · Advanced (children: Resources & scaling, Placement, Health checks)
2. Deployments · Runtime logs · Terminal · Metrics
3. Previews · Shared variables · Danger zone

### Component catalog (same components everywhere: create, edit, details, lists)

- **Settings section** `SettingsSection` (`shared/ui/Form.tsx`): underlined anchor title,
  actions right, well with `FieldGroup`s (bold 14px title + ⓘ, divider between groups)
  and `FieldGrid` (2 columns ≥768px). Every field is `FormField` (13px label, ⓘ
  `InfoHint`, control 32px, 12px help/error). Toggles are `ToggleRow`. Create wizards
  and edit pages use the SAME sections and the SAME editors (env vars, ports, volumes),
  so configuring and editing a resource look identical.
- **Collection card**: `LayerCard flush` with title, header actions = search (left) +
  `Filter` + primary `+ Add` (right), `nx-table nx-table--stack` rows 48px, bare status,
  short commit hash in mono, relative time, `⋯` row menu at the far right,
  `Pagination` footer (`1–10 of 134 · 10 / page · ‹ ›`).
- **Empty in card**: `ResourceEmpty` (icon tile, title, one line, optional action).
- **Env vars**: settings card (build-time vs runtime, show values in logs) + collection
  of variables with search, Filter, `+ Add`, and a `Developer view` toggle (raw `.env`
  textarea, Railway/Coolify). Secrets masked with reveal button.
- **Ports / storage**: collection cards with the same table + add row form.
- **Danger zone** `DangerZone`: red-tinted box, `● Permanent`, resource name bold,
  consequence bullets, red action → `ConfirmDestructiveDialog` (type the name).
- **Family overview** `StatTile` grid (icon tile, big number, title, description).
- **Page header** (non-resource pages): 24px title (+ gear link to settings) and 13px
  summary with the parent in bold; secondary + primary actions on the right.
- **Deployments list**: Status · Source (Manual/API/Webhook) · Commit (hash + message) ·
  Started (relative, sortable) · Duration · Node; search + Filter; pagination.
- **Logs**: one card, toolbar (stream/follow, search, level filter, download, wrap),
  monospace viewport on `--nx-log-bg`, skeleton while connecting.

### Sidebar metrics
Rows 38px pitch (36px row + 2px gap), 30px tiles, group gap 16px + divider, section
label 10.5px uppercase with 8px below, content padding 12px.
