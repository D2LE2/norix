# Scoped variable stores (overview)

**Status:** schema and ADR in [#249](https://github.com/D2LE2/norix/issues/249); organization CRUD [#251](https://github.com/D2LE2/norix/issues/251); team [#252](https://github.com/D2LE2/norix/issues/252); project + environment [#253](https://github.com/D2LE2/norix/issues/253); application private + refs [#254](https://github.com/D2LE2/norix/issues/254); full merge [#250](https://github.com/D2LE2/norix/issues/250); Overview stats [#255](https://github.com/D2LE2/norix/issues/255). User guide: [environments-variables.md](./environments-variables.md).

Norix supports **shared** variables and secrets at multiple levels (organization, team, project, environment) plus per-application private values ([#248](https://github.com/D2LE2/norix/issues/248)).

## Scopes (`variable_scope_type`)

| Scope | Meaning |
|-------|---------|
| **organization** | Platform-wide defaults for the whole server (one store per org). **CRUD:** Access → Teams → **Organization shared variables**; `TeamService` org variable RPCs. |
| **team** | Shared inside a team. **CRUD:** team detail → **Team shared variables**; `TeamService` team variable RPCs. |
| **project** | Shared inside a project. **CRUD:** project detail → **Project shared variables**; `ProjectService` project variable RPCs. |
| **environment** | Shared inside a project environment. **CRUD:** same project page for the selected env; `ProjectService` environment variable RPCs. |
| **application** | Private store for one workload. **CRUD:** `WorkloadService.List/Upsert/DeleteApplicationSharedVariable`. Legacy/private UI editor still uses `workloads.env_vars` (wins last in merge). |
| **refs** | Opt-in links in `workload_variable_refs`. **CRUD:** app edit → Shared variable refs; `WorkloadService` ref + catalog RPCs. |

## Encryption and masking

Each value is stored with **AES-GCM** using `NORIX_BUILD_SECRETS_KEY` ([ADR-003](../adr/ADR-003-build-secrets.md), [ADR-007](../adr/ADR-007-scoped-variable-stores.md)).

List responses never return plaintext for `is_secret` entries — they use `********`.

## Merge order

`ResolveWorkloadEnv` (desired state / GetWorkload): organization → team → project → environment → application store → refs → `env_vars`. Optional `NORIX_ENV_STRICT=1` fails on conflicting duplicate keys.

## Overview

`TeamService.GetSharedVariableUsageStats` powers the Overview **Shared variables** card (counts only; no secret values).
