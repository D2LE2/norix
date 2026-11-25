# Environments and shared variables

Norix merges **project environments** with **hierarchical shared variables** so apps get a predictable env at deploy time ([epic #248](https://github.com/D2LE2/norix/issues/248), [ADR-007](../adr/ADR-007-scoped-variable-stores.md)).

## Environments

Each project has one or more **environments** (for example `production`, `staging`). Workloads belong to exactly one environment. Use the project page environment tabs to switch context; shared env-scoped keys and app lists follow the selected environment.

See also: [getting started](./getting-started.md), [variable stores overview](./variable-stores.md).

## Variable scopes

| Layer | Where you edit | Who sees it |
|-------|----------------|-------------|
| Organization | Access → Teams → Organization shared variables | Whole tenant |
| Team | Team detail → Team shared variables | That team |
| Project | Project → Project shared variables | That project |
| Environment | Project → selected env → Environment shared variables | That env only |
| Application private | App edit → env editor (`env_vars`) and optional application store | One workload |
| Explicit refs | App edit → **Shared variable refs** | Opt-in keys from upper scopes |

## Merge order (later wins)

When the control plane builds agent desired state (`ResolveWorkloadEnv`):

1. organization  
2. team  
3. project  
4. environment  
5. application private store  
6. explicit `workload_variable_refs` (optional alias becomes the env key)  
7. workload `env_vars` (UI private editor)

Set `NORIX_ENV_STRICT=1` on the control plane to **fail deploy resolution** when the same key appears in two layers with different values (same value is allowed).

## Secrets

- Values with `is_secret` are AES-GCM encrypted at rest (`NORIX_BUILD_SECRETS_KEY`).
- List/Get APIs return `********` for secrets; Reveal is owner/admin and audited.
- Shared refs never copy the secret into the app row — they point at the store entry.

## Overview usage

Overview shows aggregate counts (keys by scope, refs, apps with refs, top keys, unused keys) **without** secret values.

## Threat notes (operators)

- Treat `NORIX_BUILD_SECRETS_KEY` like a KMS key; rotate with downtime planning.
- Prefer shared refs over duplicating secrets into every app.
- Members can list keys; only mutators write; plaintext reveal is audited.
- Do not put secrets in compose git repos when a scoped store or ref will do.

## Related

- Spanish: [es/environments-variables.md](./es/environments-variables.md)
- Schema / ADR: [ADR-007](../adr/ADR-007-scoped-variable-stores.md)
- Short store notes: [variable-stores.md](./variable-stores.md)
