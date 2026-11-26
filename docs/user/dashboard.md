# Dashboard overview

After login you land on **Overview**. The left sidebar (shadcn Sidebar, #174) is the primary map of the product. Collapse with the rail / **Ctrl+B** (⌘B on macOS); state is stored in `localStorage` (`norix-sidebar`).

| Group | Nav item | What it is for |
|---|---|---|
| Apps | **Overview** | Fleet pulse: projects, nodes online, recent activity |
| Apps | **Projects** | Apps you own — create projects and workloads |
| Apps | **App templates** | One-click catalog of container starters — [user guide](./app-templates.md) |
| Apps | **Backups** | Control-plane Postgres dumps, alerts and restore (`/ops`) |
| Infrastructure | **Regions & nodes** | Agents, join tokens, cordon/drain, **Update agent** |
| Infrastructure | **Databases** | Managed database instances |
| Infrastructure | **Domains** | Hostnames, routes, TLS — list/detail share status; detail shows TLS phase + retry while pending (#234) |
| Infrastructure | **Networks** | Overlay / network status |
| Platform | **Sandboxes** | Ephemeral environments — [user guide](./sandboxes.md) |
| Platform | **Previews** | PR preview deployments |
| Platform | **Runtimes** | Wasm / alternate runtimes |
| Platform | **Observability** | Metrics / signals |
| Access | **Access** | Teams, members, SSO-related settings |
| Access | **Settings** | Notification channels per project (#226; moved off the project page) |

The top bar has breadcrumbs, **New app**, locale, theme, and a user menu. The version under the logo is the **control plane** version (`GET /status`), not each agent’s version (agents are listed under Nodes).

## Language (#65)

Use the **language** control on the login card or in the top bar to switch between English and Spanish. The choice is stored in `localStorage` (`norix-locale`). Critical onboarding paths (auth, projects, node join, common deploy errors) are translated; other ops screens may remain English in this release.

## Navigation and layout

Jump between pages with **Ctrl/Cmd+K** (command palette). Sidebar active accent is green. Native selects keep readable option colors in dark mode.

Agent CPU/RAM charts on Overview read `metric_samples` written on each agent **Heartbeat** (`node_cpu_usage_percent`, `node_memory_free_mb`). The chart uses **two Y-axes** (CPU % left, free RAM GB right) so the series stay readable; a single sample is padded into a flat segment until more heartbeats arrive. Live gauges on the node cards come from the same heartbeat fields on `nodes`. If the chart is empty, keep an agent online for one heartbeat cycle (~10s), or open **Nodes** when none are online.

Every list page follows the same pattern: a header with summary metric cards, a searchable table, and a detail page you open from each row. Creating something (a project, an app, a domain, a sandbox) opens a dialog, and destructive actions such as deleting an app, draining a node, rolling back or restoring a backup always ask for confirmation first. The **application detail** page groups everything about one app in tabs, starting with a dense **Summary** card that shows the endpoint, key metrics, placement, network, environment and volumes. Copy actions (join tokens, install commands) show a short confirmation toast; never paste join tokens into public screenshots or docs. The change history of the UI lives in [`CHANGELOG.md`](../../CHANGELOG.md), and implementation notes are in [`web/README.md`](../../web/README.md).
