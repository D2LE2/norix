# Norix — Estado vs plan S0–S22

**Fecha:** 2026-11-16 (revisión parcial 2026-11-25)  
**Plan canónico:** [`docs/archive/sprints/PLAN_SPRINTS_S0_S22.md`](./archive/sprints/PLAN_SPRINTS_S0_S22.md)  
**Visión / backlog:** [`VISION.md`](../VISION.md) · [`ISSUES.md`](../ISSUES.md)  
**Changelog:** [`CHANGELOG.md`](../CHANGELOG.md) · **versión en árbol:** [`VERSION`](../VERSION) = `1.0.0-beta.5`  
**Guía de usuario:** [`docs/user/`](./user/)  
**Colaborar:** [`CONTRIBUTING.md`](../CONTRIBUTING.md) · [`CONTRIBUTING.es.md`](../CONTRIBUTING.es.md) · [`README.es.md`](../README.es.md)  
**Hito código:** **Beta** — **no GA**  
**Hito release:** `v1.0.0-beta.5` publicado; siguiente: [`v1.0.0-rc.1`](https://github.com/D2LE2/norix/milestone/2) (epic [#291](https://github.com/D2LE2/norix/issues/291))

---

## 1. Dónde estamos (honesto)

| | |
|---|---|
| **Fase plan** | S0–S22 en código; GA aplazado |
| **Gitflow** | **Solo `main`**: issue → rama desde `main` → PR a `main`. `develop` retirada |
| **Remoto** | Default branch = `main`; tags pre-release `v1.0.0-beta.1`…`beta.5` |
| **CI** | Protecciones en `main`; escaneo de vulnerabilidades, upgrade smoke y E2E multinodo en CI (este último aún no es check obligatorio, #312) |
| **Backlog** | beta.5 publicado; trabajo hacia rc.1 en el milestone `v1.0.0-rc.1` |

### Por qué Beta y no GA

- La superficie S0–S22 es amplia. El mínimo de Stage 0 para beta.5 está cerrado, pero queda trabajo residual de seguridad (#319 y la label `stage/0`).
- El E2E multinodo corre en CI pero todavía no es un check obligatorio (#312); varias funciones de operación siguen detrás de flags o en Experimental.
- Beta comunica “usable en happy path, aún endureciendo”.

### Qué aporta beta.4 (ver `CHANGELOG`)

- Versión real en CP / UI / agent (`/status`, badge bajo el logo).
- Update / uninstall CLI para CP + agent; docs oficiales `docs/user/`.
- Gitflow main-only; pins de installer/docs a `v1.0.0-beta.4`.

### Qué aporta beta.5 (ver `CHANGELOG`)

- Deploy honesty (#59/#60/#63), Stage 0 trust slice (#7/#9/#12/#3/#11).
- Docs/status/TLS/troubleshooting/repo metadata (#30/#33/#31/#32/#67).
- Upgrade smoke N-1→N, deploy progress UI, first-run onboarding (#38/#36/#19).

---

## 2. Madurez de funcionalidades

La matriz de madurez canónica está en [`VISION.md` §3](../VISION.md). Este documento ya no la duplica: las dos copias se habían desincronizado (por ejemplo, Firecracker figuraba como «Planned» aquí y como «GA» en VISION). La reconciliación completa con el código se sigue en [#354](https://github.com/D2LE2/norix/issues/354).

> **No etiquetar Experimental como «listo».** Micro-VM (Cloud Hypervisor y Firecracker) y Wasm son **Experimental** mientras sigan abiertos #340, #341 y #342.

---

## 3. Tablero S0–S22

| Sprint | Estado doc | Notas |
|---|---|---|
| S0 | Parcial | Spikes KVM |
| S1–S21 | Cerrado (código) | Ver `docs/archive/sprints/SPRINT_*` |
| S22 | Release abierto | Tags beta en curso |

Flags útiles: `NORIX_APPLY_WIREGUARD`, `NORIX_MICROVM_*`, `NORIX_AUTOSCALER`, `NORIX_ACME_*`, `NORIX_BACKUP_S3_*`, `NORIX_TELEMETRY`, `NORIX_WASM_SERVE=0` (opt-out), `NORIX_ALLOW_INSECURE_DEV_SECRETS`, `NORIX_CORS_ALLOW_WILDCARD`.

---

## 4. Checklist operativo

### `v1.0.0-beta.4`

- [x] Versión real CP/UI/agent + update/uninstall path
- [x] Docs usuario `docs/user/`
- [x] Tag / release assets según workflow de release

### `v1.0.0-beta.5`

- [x] Waves A–D del milestone (#82)
- [ ] Smoke post-tag: install → agent con Docker → deploy → check/update CLI → `/status` = UI

### Stage 0 residual (rc)

Los issues originales de Stage 0 (#3–#13) están cerrados. El residual se sigue en [#319](https://github.com/D2LE2/norix/issues/319) y en los issues con label [`stage/0`](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0) (por ejemplo #365 RLS, #366 fuerza bruta en login, #368 bootstrap, #378 instalador).

### Antes de GA `v1.0.0`

Stage 0 cerrado · E2E multinodo como check obligatorio (#312) · upgrade N-1→N como check obligatorio (#313) · docs de upgrade probadas.

### Stage 4 (ecosystem) — en curso hacia `1.0.0`

- [x] MCP server (`mcp/`, `norix-mcp`) deploy/status/logs/rollback/scale + PAT + docs AI (#53)
- [x] Terraform provider (`terraform-provider-norix/`, projects/workloads/domains/nodes + TF_ACC) (#57)
- [x] Team quotas + usage metering (`max_workloads` / `max_replicas`, enforce create/update/autoscale, GetTeamUsage) (#56)
- [x] SAML SSO (metadata import, ACS, SP metadata, login UI) (#55)
- [x] Dashboard i18n ES + locale switch (#65) — auth/nav/projects/nodes join; resto ops puede seguir en EN
- [x] Sandboxes API + CLI (`RunSandbox`, `norix sandbox run`, micro-VM when available) (#50)
- [x] Micro-VM: OCI→rootfs, kernel fetch, TAP/logs, docs de aislamiento, smoke en CI (#46). **Experimental**: el guest aún no ejecuta el entrypoint (#342)
- [x] Firecracker backend (same lifecycle as Cloud Hypervisor) (#51)
- [x] App catalog (#54) — MVP: embed YAML, 3 starters, List/Deploy RPC, `/app-templates`

---

## 5. Smoke local

```bash
curl -s http://127.0.0.1:8080/healthz
curl -s http://127.0.0.1:8080/status
```

Installer: `scripts/get-norix.sh` (`NORIX_REF=main` o tag) · Agent: `scripts/install-agent.sh`.
