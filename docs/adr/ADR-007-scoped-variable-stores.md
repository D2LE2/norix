# ADR-007: Scoped variable stores (shared + app-private)

## Status

Accepted (epic [#248](https://github.com/xiron902224/norix/issues/248), issue [#249](https://github.com/xiron902224/norix/issues/249))

## Context

Norix today stores **per-workload** env in `workloads.env_vars` (AES-GCM envelope per key — [#8](https://github.com/xiron902224/norix/issues/8), [ADR-003](./ADR-003-build-secrets.md)). PaaS operators want **shared** configuration and secrets at multiple levels (org, team, project, environment) plus **app-private** values, with optional **opt-in references** from an application to shared keys.

Full CRUD APIs and UI are tracked in [#251](https://github.com/xiron902224/norix/issues/251) and [#254](https://github.com/xiron902224/norix/issues/254). This ADR + schema establish the data model and crypto/merge rules before those surfaces ship.

Project **environments** (issue [#223](https://github.com/xiron902224/norix/issues/223)) are not merged yet. The `environment` scope type is reserved; `scope_id` is an opaque UUID with **no FK** to `project_environments` until that migration exists.

## Decision

### Scopes

PostgreSQL enum `variable_scope_type`:

| Scope | `scope_id` meaning |
|-------|-------------------|
| `organization` | Same UUID as `organization_id` (one store per org) |
| `team` | `teams.id` (validated in API when CRUD lands) |
| `project` | `projects.id` |
| `environment` | Future `project_environments.id` (#223) — UUID only for now |
| `application` | `workloads.id` (private store for one app) |

At most one `variable_stores` row per `(organization_id, scope_type, scope_id)`.

### Tables (migration 000040)

- **`variable_stores`** — scope container + optional description.
- **`variable_entries`** — `key`, `ciphertext`, `nonce`, `is_secret` (per-value flag; plaintext config vs secret).
- **`workload_variable_refs`** — an app **opts in** to a key from a shared store (`store_id`, `entry_key`, optional `alias` for the resolved env name).

All tables use **tenant RLS** on `organization_id` (`app.current_tenant_id`), same pattern as compose stack variables.

### Encryption

- Per-entry **AES-256-GCM** via `NORIX_BUILD_SECRETS_KEY` (same key as workload env, build secrets, TOTP — [ADR-003](./ADR-003-build-secrets.md)).
- Storage: `BYTEA` ciphertext + nonce on `variable_entries` (like `compose_stack_variables`).
- Dev: `NORIX_ALLOW_INSECURE_DEV_SECRETS=1` allows plaintext + dev nonce marker (never in production).

### API contract (when implemented)

- **List/get**: never return plaintext for `is_secret` entries — mask with `********` (same placeholder as workload env [#8]).
- **Reveal** (if added): explicit mutator action + audit, mirroring `RevealWorkloadEnvironment`.
- **RBAC** (default intent for #251): org `owner`/`admin` read/write all scopes in the org; `member` read non-secret shared vars, write only app-private store on workloads they can mutate.

### Resolve order (merge)

When building the effective env for a workload (#248), merge maps in **increasing priority** (later wins on key collision):

1. Organization → 2. Team → 3. Project → 4. Environment → 5. Application private store → 6. Explicit `workload_variable_refs` (and legacy `workloads.env_vars` until migrated).

Helper: `MergeScopedVariables` in `control-plane/internal/db/variable_stores.go` (unit-tested; agent apply wiring is a follow-up).

### Non-goals (v1 schema)

- External secret managers (Vault, AWS SM) — document only.
- Automatic backfill of `workloads.env_vars` into scoped stores.
- FK from `environment` scope to `project_environments` until #223 merges.

## Consequences

- Operators still manage a single `NORIX_BUILD_SECRETS_KEY`; rotation affects all encrypted columns.
- #223 can add `project_environments` and optionally tighten `environment` scope with FK + backfill without renaming enums.
- #251/#254 implement HTTP/RPC CRUD and UI; agent receives merged env on apply in a later issue.

## Follow-up

- [#223](https://github.com/xiron902224/norix/issues/223) — `project_environments` + FK or check constraint on `environment` `scope_id`.
- [#251](https://github.com/xiron902224/norix/issues/251) / [#254](https://github.com/xiron902224/norix/issues/254) — API and web UX.