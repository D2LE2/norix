# Documentation map

**Español:** [`README.es.md`](./README.es.md)

Where to read / write docs in this repo. Collaborators: start at [`CONTRIBUTING.md`](../CONTRIBUTING.md) / [`.es.md`](../CONTRIBUTING.es.md).

| Audience | Start here |
|---|---|
| **Platform users** (dashboard) | **[`user/`](./user/README.md)** · [Español](./user/es/README.md) — official product guide |
| **Operators** (install on a VPS) | [`README.md`](../README.md) · [`README.es.md`](../README.es.md) · [`runbooks/BARE_INSTALL.md`](./runbooks/BARE_INSTALL.md) |
| **Collaborators / developers** | [`CONTRIBUTING.md`](../CONTRIBUTING.md) · [`CONTRIBUTING.es.md`](../CONTRIBUTING.es.md) — local: Postgres + CP `:8080` + Vite `:5173` (+ agent) · **Map of the codebase (ES):** [`ESTRUCTURA_Y_ARQUITECTURA.md`](./ESTRUCTURA_Y_ARQUITECTURA.md) |
| **Product status / roadmap** | [`VISION.md`](../VISION.md) · [`ESTADO_Y_PLAN_V1.md`](./ESTADO_Y_PLAN_V1.md) · [`ISSUES.md`](../ISSUES.md) · **Issue order (ES):** [`PLAN_DE_TRABAJO_ISSUES.md`](./PLAN_DE_TRABAJO_ISSUES.md) |
| **Runbooks** | [`INCIDENT_RESPONSE.md`](./runbooks/INCIDENT_RESPONSE.md) / [ES](./runbooks/INCIDENT_RESPONSE.es.md) (something goes wrong) · [`DISASTER_RECOVERY.md`](./runbooks/DISASTER_RECOVERY.md) / [ES](./runbooks/DISASTER_RECOVERY.es.md) (the server of the panel is lost) · [`SLO.md`](./runbooks/SLO.md) / [ES](./runbooks/SLO.es.md) (objectives and alerts) · [`STAGE0_RC1_CHECKLIST.md`](./runbooks/STAGE0_RC1_CHECKLIST.md) / [ES](./runbooks/STAGE0_RC1_CHECKLIST.es.md) (security checklist) · [`BARE_INSTALL.md`](./runbooks/BARE_INSTALL.md) / [ES](./runbooks/BARE_INSTALL.es.md) · [`BETA1_3NODE_INSTALL.md`](./runbooks/BETA1_3NODE_INSTALL.md) (multi-node, in Spanish) · [`AGENT_CP_RESTART_ADOPT.md`](./runbooks/AGENT_CP_RESTART_ADOPT.md) / [ES](./runbooks/AGENT_CP_RESTART_ADOPT.es.md) (restart, adoption, acks) · [`STUCK_DELETING.md`](./runbooks/STUCK_DELETING.md) / [ES](./runbooks/STUCK_DELETING.es.md) (`deleting`, `orphaned`) · [`MIGRATION_PERMISSIONS.md`](./runbooks/MIGRATION_PERMISSIONS.md) / [ES](./runbooks/MIGRATION_PERMISSIONS.es.md) (dual-DSN migrations, RLS) · [`S7_OPERATIONS.md`](./runbooks/S7_OPERATIONS.md) / [ES](./runbooks/S7_OPERATIONS.es.md) (backups, alerts, upgrades) · [`CI_KVM_RUNNER.md`](./runbooks/CI_KVM_RUNNER.md) / [ES](./runbooks/CI_KVM_RUNNER.es.md) (the CI with virtual machines) · [`POSTGRES_HA_FAILOVER.md`](./runbooks/POSTGRES_HA_FAILOVER.md) / [ES](./runbooks/POSTGRES_HA_FAILOVER.es.md) (Patroni HA) |
| **Agent in production** | [`AGENT_PRODUCTION_CHECKLIST.md`](./AGENT_PRODUCTION_CHECKLIST.md) |
| **Architecture** | [`ARQUITECTURA_Y_BUENAS_PRACTICAS.md`](./ARQUITECTURA_Y_BUENAS_PRACTICAS.md) — where code lives and how web, control plane and agent connect |
| **Auth (TOTP / OIDC)** | [`AUTH_OIDC_TOTP.md`](./AUTH_OIDC_TOTP.md) / [ES](./AUTH_OIDC_TOTP.es.md) |
| **Security** | [`SECURITY.md`](../SECURITY.md) / [ES](../SECURITY.es.md) · [`threat-model-s19.md`](./threat-model-s19.md) · [Sandboxes](./threat-model-sandboxes.md) |
| **Upgrade / uninstall** | [`UPDATE_AND_UNINSTALL.md`](./UPDATE_AND_UNINSTALL.md) · [ES](./UPDATE_AND_UNINSTALL.es.md) · [`UPGRADE.md`](./UPGRADE.md) · [ES](./UPGRADE.es.md) |
| **Component READMEs** | [`agent/`](../agent/README.md) · [`cli/`](../cli/README.md) (Rust) · [`control-plane/`](../control-plane/README.md) · [`web/`](../web/README.md) · [`mcp/`](../mcp/README.md) · [`terraform-provider-norix/`](../terraform-provider-norix/README.md) · SDKs: [`sdk/go`](../sdk/go/README.md), [`sdk/python`](../sdk/python/README.md), [`sdk/typescript`](../sdk/typescript/README.md) |
| **Archive** | [`archive/`](./archive/README.md) — sprint closure notes and the original S0–S22 plan (historical; prefer VISION / ESTADO) |
| **ADRs** | [Index with their state](./adr/README.md): [ADR-001 stack](./adr/ADR-001-stack.md) · [ADR-002 Postgres-only v1](./adr/ADR-002-postgres-only-v1.md) · [ADR-003 build secrets](./adr/ADR-003-build-secrets.md) · [ADR-004 agent auth](./adr/ADR-004-agent-auth.md) · [ADR-005 Rust CLI](./adr/ADR-005-rust-cli.md) · [ADR-006 node web shell](./adr/ADR-006-node-web-shell.md) (#196) · [ADR-007 scoped variable stores](./adr/ADR-007-scoped-variable-stores.md) (#249) · [ADR-008 apps that stop without visits](./adr/ADR-008-idle-apps.md) (Proposed, #356) · [ADR-009 sandboxes scope](./adr/ADR-009-sandboxes-scope-and-releases.md) · [ADR-010 isolation tiers](./adr/ADR-010-sandbox-isolation-tiers.md) · [ADR-011 guest/channel/snapshots](./adr/ADR-011-sandbox-control-plane-guest-snapshots.md) (Proposed; epic [#338](https://github.com/D2LE2/norix/issues/338)) |
| **Proposals** | [`proposals/`](./proposals/): [`SELFHOST_INSTALL.md`](./proposals/SELFHOST_INSTALL.md) (implemented as `scripts/get-norix.sh`) |
| **Web shell** | [`user/web-shell.md`](./user/web-shell.md) · [ES](./user/es/web-shell.md) |

## Language

- English is canonical for code comments and most `docs/`.
- Spanish entry points: `README.es.md`, `CONTRIBUTING.es.md`, and [`user/es/`](./user/es/README.md) for the user guide. Every page of the user guide exists in both languages, and every `.es.md` page has the sections of the English one; CI checks both.
- Runbooks may be Spanish when they target the local ops audience.

## Writing rules

- User-facing behavior change → update the relevant runbook + short **Cómo probarlo** in the PR template.
- Do not duplicate long install guides in CONTRIBUTING; link to README / BARE_INSTALL.
- Prefer linking GitHub issues over copying backlog into docs. Sprint closure notes are archived under [`archive/sprints/`](./archive/sprints/) and are no longer updated.
- Contributors on the README use [contrib.rocks](https://contrib.rocks) (auto from merged PRs) plus a short maintainer table.
