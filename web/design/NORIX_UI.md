# Norix UI: design language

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
- **Identity stays Norix**: chlorophyll green on forest green, never neutral grey. Never Coolify purple, never cream/terracotta.

## 2. Tokens (see `src/index.css`)

Approved with the prototype of #598. Every neutral has some green in it: the panel
is recognisable without the logo. Do not write colours in the pages, use the tokens.

| Token | Dark | Light | Use |
|---|---|---|---|
| `--nx-canvas` | `#14231c` | `#edf3ef` | page |
| `--nx-sidebar` | `#0f1c16` | `#dfe9e3` | menu |
| `--nx-well` | `#1b2f26` | `#ffffff` | cards, dialogs, controls |
| `--nx-sunk` | `#101e18` | `#e3ece7` | logs, code, anything under the surface |
| `--nx-divider` | `#2d4539` | `#c8d7ce` | borders and lines |
| `--nx-fg` / `dim` / `faint` | `#e8f1ec` / `#b0c3b8` / `#92a89c` | `#13231b` / `#42584c` / `#54695e` | text: main, secondary, details |
| `--nx-brand` | `#25854c` | `#1f7a45` | the main action, with white text |
| `--nx-brand-text` | `#8fe0b0` | `#1a6b3c` | links, focus ring, current icon |
| `--nx-brand-wash` | `#20402f` | `#d3e8db` | current row, hover |
| `--nx-ok` / `warn` / `err` / `idle` | `#46b877` / `#e6b04a` / `#f2857a` / `#61786b` | `#1b8045` / `#a56c00` / `#b83227` / `#8a9c92` | the square of a state |
| `--nx-warn-text`, `--nx-err-wash` | `#edbf69`, `#3a2724` | `#855700`, `#f8e3e0` | words of a warning, background of a problem |

`e2e/contrast.spec.ts` checks 4.5:1 for every text on every surface where it is used.

Type: Atkinson Hyperlegible Next, and its Mono only for logs, code, commits and
identifiers. Both are inside the panel: it asks no other server for them.
Sizes: 13 details (`text-xs`) · 15 everything else (`text-sm`) · 18 title of a card
· 30 title of a page (25 on a phone). Weights: 400 text, 550 buttons and states,
650 titles. Sentence case always, never capitals for a label.

Sizes: controls 40px (36 inside a table) · rows 54px · radius 8 controls, 12 cards.
Surfaces are flat: one card, one line around it, no box inside a box and no shadow.
Only what floats has a shadow. Motion: 150ms of colour, and 1px when you press.
`prefers-reduced-motion` stops all of it.

## 3. Shell

```
┌───────────────┬──────────────────────────────────────────────────────────┐
│ norix      ⇤  │ Projects / shop / api  ■ Running         [Redeploy ▾]    │  60px
│ [Search  C-K] ├──────────────────────────────────────────────────────────┤
│ Home          │                                                          │
│ Projects  1 failing    Page title (30px)              [One main action]  │
│ Nodes  2 of 3 │  Summary (15px)                                          │
│ Domains       │  ┌ card ───────────────────────────────────────────────┐ │
│ Databases     │  │ title                                               │ │
│ Backups       │  │ table or form                                       │ │
│ …             │  └─────────────────────────────────────────────────────┘ │
│               │                                                          │
│ Team & access │                                                          │
│ Notifications │                                                          │
│ ───────────── │                                                          │
│ Account       │                                                          │
└───────────────┴──────────────────────────────────────────────────────────┘
```

- Sidebar 224px / 64px collapsed (`Ctrl/⌘+B`), state in `localStorage`. The search
  and the account never move: only what is between them scrolls.
- The menu shows every page, in four groups. Nothing is folded behind a "More" (#626).
- `TaskIndicator`: everything that is running, in the top bar of every page. It turns, it
  ends green, or it stays red until somebody opens the task. A new kind of long work
  must be added to `internal/db/tasks.go` and `tasks.ts`.
- A number in the menu says what needs attention, in words and in red.
- Account: my account, theme, language, sign out, version.
- Below 768px: 56px bar with the menu button, the page and the search; the menu is
  a drawer, and the focus goes back to its button when it closes.
- One main (green) action on each page, next to its title. The top bar adds none.
- Search (`CommandPalette`, `find.ts`): applications, databases, projects, nodes,
  domains, sections of an application and pages. A new page must be added to `PAGES`.
- Resource pages call `useResourceChrome({...})` to register: title, status,
  actions (top bar HUD from `xl`, in-flow header below), and the resource menu
  (sidebar). Never add a second tab row for main destinations.

## 4. Components (`src/shared/ui`)

- `PageHeader`: the title says what happens ("1 of 5 needs attention") when the page
  has something to say; 15px summary, actions right; stacks on mobile.
- `LayerCard`: one flat card (12px) with its title row. `flush` for tables. Keep one collection per card: toolbar, table, pagination.
- `StatusBadge`: a 10px square and the word, no pill. The square breathes while busy.
  Colour is never the only signal: the text always says the state.
- `DataTable` (`nx-table` classes) — 40px header, 54px rows, row action at the
  far right; under 640px rows become stacked cards using `data-label`.
- `ResourceEmpty` — icon tile 44px, 14px title, 13px description (max 28rem),
  one primary action. No dashed border inside a card.
- `ConfirmDestructiveDialog` — consequences listed, type-to-confirm name,
  destructive button disabled until it matches; focus starts on the input.
- `SplitAction` — main state-dependent action + caret menu; Stop/Delete last in
  error colour.
- `ResourceWorkspace` — 210px grouped settings sub-nav + content (from `xl`);
  wrapped link grid above content below `xl`.
- Notices (sonner): bottom right corner, never in the centre; 4s, say what happened with the same verb as the
  button ("Deployed", "Deleted"), link to the affected resource when useful.

## 5. Rules

1. One primary button per area. Other actions neutral, destructive in red text.
2. Every list has loading (skeleton rows), empty (`ResourceEmpty`), and error
   (`Alert` with what failed and a Retry) states.
3. All user-visible copy goes through `t()`; keys live in
   `shared/i18n/modules/<feature>.ts` (English) and `modules/es/<feature>.ts` (Spanish).
   The browser downloads Spanish only for whoever reads it (`loadMessages`).
   A text written in a page fails `e2e/words.spec.ts`; names, examples and API values are in its `SAME` list.
   A large library (chart, terminal) goes in its own component with `lazy()` and a `Skeleton`; `bun run check:size` measures the start.
4. Keyboard: every action reachable, visible focus ring (2px brand), dialogs
   trap focus and return it, `aria-live="polite"` on deploy status and logs.
5. Usable at 375px: no horizontal page scroll; tables stack.
6. Routes are lazy (`React.lazy`) so login never downloads xterm.

## 6. Words

The panel, the user guides and the messages use the same word for the same thing.
A word in the last column does not appear in a text of the panel:
`e2e/words.spec.ts` checks both languages. The API, the CLI and the names of
settings (`NORIX_…`) keep their own names.

| English | Spanish | Do not use |
|---|---|---|
| Node: a server where your apps run | Nodo: un servidor donde se ejecutan tus apps | agent, worker, host, fleet (`norix-agent` is only the name of the program) |
| App | App | workload, application, aplicación |
| Panel | Panel | control plane |
| Replica | Réplica | instance, copy |
| Backup | Copia (the page of the panel is **Backups**) | backup inside a Spanish sentence |
| Deploy | Desplegar, despliegue | redeploy, deploy in Spanish |
| Go back to this version | Volver a esta versión | rollback |
| Scheduled job, run | Tarea programada, ejecución | cron job, cron, scheduler |
| Pause a node · Use again | Pausar un nodo · Volver a usar | cordon |
| Empty a node | Vaciar un nodo | drain |
| Key to add a node | Clave para añadir un nodo | join token, enroll |
| Connected · Not connected | Conectado · Sin conexión | online, offline, heartbeat |
| Address · Port on the node | Dirección · Puerto en el nodo | endpoint, host port |
| Internet access | Salida a internet | egress, allowlist |
| Private network | Red privada | overlay, mesh |
| Health check | Comprobación de salud | probe, readiness, liveness |

- Say what happens to the person, not how it works inside: “It takes a few
  seconds”, not “the agent reconciles on the next heartbeat”.
- An error says what happened and what to do next.
- Explain a necessary term the first time that a page uses it.

## 7. Coolify behaviour reference (verified on a live Coolify v4.7.9, 2026-11-26)

Reference screenshots: `~/.claude/jobs/6a119292/tmp/shots/coolify/*.png` (local only).

### Which pages swap the sidebar

| Page | Sidebar | Top bar |
|---|---|---|
| Dashboard, Projects list, Project, Environment, project/env settings | **Main menu** (current family tile active, e.g. Projects) | crumbs with ⌃⌄ switchers |
| Application / service / database / node / domain detail | **Resource menu** replaces main menu; back row `‹ Dashboard` (chevron left, label centred). Pressing it shows the main menu headed by a filled `my-app ›` row that reopens the resource menu (no page load). | crumbs `Projects / project ⌃⌄ / env ⌃⌄ / app ⌃⌄`, `● Running` status, deploy activity, `Links ▾`, split primary `Redeploy ▾` |
| Settings families (Team & access, Notifications, Shared variables, Settings) | **Family menu**; back row shows the family name (`‹ Shared variables`) | crumb `Org / Family` |

In Norix the back row goes to the page above (`‹ shop`), and under it the menu shows the name
and the state of the resource (#599). Routes: `/projects/:projectId/workloads/:workloadId/:section?`, `/databases/:id/:section?`,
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
- **Page header** (non-resource pages): 30px title (+ gear link to settings) and 15px
  summary with the parent in bold; secondary + primary actions on the right.
- **Deployments list**: Status · Source (Manual/API/Webhook) · Commit (hash + message) ·
  Started (relative, sortable) · Duration · Node; search + Filter; pagination.
- **Logs**: one card, toolbar (stream/follow, search, level filter, download, wrap),
  monospace viewport on `--nx-log-bg`, skeleton while connecting.

