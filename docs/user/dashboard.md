# Dashboard overview

After login you land on **Overview**. The left sidebar (shadcn Sidebar, #174) is the primary map of the product. Collapse with the rail / **Ctrl+B** (⌘B on macOS); state is stored in `localStorage` (`norix-sidebar`).

| Group | Nav item | What it is for |
|---|---|---|
| Apps | **Overview** | Fleet pulse: projects, nodes online, recent activity |
| Apps | **Projects** | Apps you own — create projects and workloads |
| Apps | **Deployments** (Ops) | Backups, alerts, deployment-oriented ops views |
| Infrastructure | **Nodes** | Agents, join tokens, cordon/drain, **Update agent** |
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

## Design system (#173–#183)

Jump between pages with **Ctrl/Cmd+K** (command palette). Sidebar active accent is green. Native selects keep readable option colors in dark mode.

Agent CPU/RAM charts on Overview read `metric_samples` written on each agent **Heartbeat** (`node_cpu_usage_percent`, `node_memory_free_mb`). The chart uses **two Y-axes** (CPU % left, free RAM GB right) so the series stay readable; a single sample is padded into a flat segment until more heartbeats arrive. Live gauges on the node cards come from the same heartbeat fields on `nodes`. If the chart is empty, keep an agent online for one heartbeat cycle (~10s), or open **Nodes** when none are online.

The dashboard uses [shadcn/ui](https://ui.shadcn.com) (Tailwind CSS v4, `radix-nova`) with a **Norix green** primary (CTAs and focus rings match the sidebar accent; epic [#267](https://github.com/D2LE2/norix/issues/267)). Dark mode still toggles the `dark` class on `<html>`. Shared primitives live under `web/src/components/ui/`; earlier page migration tracked [#172](https://github.com/D2LE2/norix/issues/172). Login / create-administrator use Card + Field + Alert (#175). Overview uses Card metrics, skeletons, and empty states (#176). **Projects** uses Table + Badge status, Dialog create flow, and Empty CTAs (#177); large lists use client-side search for now (pagination later). **Project** and **application detail** pages use the same primitives: workload Table, create Dialogs, shadcn Tabs on the app page, and **AlertDialog** for destructive confirms (delete app/volume, rollback, reveal secrets) (#178). On **application detail → Summary** (#229 / epic [#267](https://github.com/D2LE2/norix/issues/267)), one dense card shows endpoint, a six-metric strip, and sectioned placement / network / env / volumes (Coolify-*inspired* density, Norix branding). **Nodes** (#179 / #203 / #221) uses dense **resource cards** (status dot, CPU/RAM meters, schedule badge, workload count) with Open / Cordon actions and **AlertDialog**-gated Drain — Coolify-*inspired* operator density, intentionally not a Coolify clone. Join-token **Dialog**, fleet/Docker **Alert** callouts, detail-page rotate / revoke, and **Sonner** toasts when copying join tokens or install commands — never paste join tokens into public screenshots or docs. **Ops pages** (#180) — Databases, Domains, Network, Sandboxes, Previews, Wasm, Observability, Operations (deployments/backups), and Teams/Access — share the same header + metric **Card** grid, **Table** (+ side detail **Card** where applicable), **Dialog** creates, **Alert** errors, and **AlertDialog** for destructive actions (domain remove, sandbox/preview destroy, backup restore, PAT revoke). Domains keep Playwright-facing copy: **Add domain**, **Assign domain**, and labels **Project** / **Target application** / **Domain**. Shared status→Badge helper, Sonner toasts, Empty/Skeleton patterns, and the command palette land in [#181](https://github.com/D2LE2/norix/issues/181); a11y/responsive polish in [#182](https://github.com/D2LE2/norix/issues/182). Sandboxes, Previews, Network (policies/nodes), and Ops backups also use list→detail routes (#213); Teams detail landed with #202. See [`web/README.md`](../../web/README.md).
