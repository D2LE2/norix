# Scoped variable stores (overview)

**Status:** schema and ADR in [#249](https://github.com/xiron902224/norix/issues/249); organization CRUD in [#251](https://github.com/xiron902224/norix/issues/251); other scopes in [#254](https://github.com/xiron902224/norix/issues/254).

Norix supports **shared** variables and secrets at multiple levels (organization, team, project, environment) plus per-application private values ([#248](https://github.com/xiron902224/norix/issues/248)).

## Scopes (`variable_scope_type`)

| Scope | Meaning |
|-------|---------|
| **organization** | Platform-wide defaults for the whole server (one store per org). **CRUD:** Access → Teams → **Organization shared variables** in the UI; `TeamService.ListOrganizationSharedVariables` / `UpsertOrganizationSharedVariable` / `DeleteOrganizationSharedVariable`. |
| team | Shared inside a team (#254). |
| project | Shared inside a project (#254). |
| environment | Shared inside a project environment (`scope_id` links when [#223](https://github.com/xiron902224/norix/issues/223) lands). |
| application | Private store for one workload (#254). |

## Encryption and masking

Each value is stored with **AES-GCM** using the same control-plane key as workload env and build secrets: `NORIX_BUILD_SECRETS_KEY` ([ADR-003](../adr/ADR-003-build-secrets.md), [ADR-007](../adr/ADR-007-scoped-variable-stores.md)).

List responses never return plaintext for `is_secret` entries — they use `********`, same as workload env today.

## RBAC (organization)

- **owner** / **admin** — list, create, update, delete organization shared variables.
- **member** — list keys; non-secrets show values; secrets stay masked.

## Merge order (later)

When building effective env for a workload, layers merge with later scopes winning on key collision: organization → team → project → environment → application → explicit refs. Agent apply wiring is a follow-up in the epic.

## Still planned

- Team / project / environment / application CRUD ([#254](https://github.com/xiron902224/norix/issues/254)).
- `environment` scope FK to `project_environments` ([#223](https://github.com/xiron902224/norix/issues/223)).
- Resolved env injection on agent apply.