# Environments and shared variables

Norix merges **project environments** with **hierarchical shared variables** so apps get a predictable env at deploy time ([epic #248](https://github.com/D2LE2/norix/issues/248), [ADR-007](../adr/ADR-007-scoped-variable-stores.md)).

## Environments

Each project has one or more **environments** (for example `production`, `staging`). Apps belong to exactly one environment. The page of the project has one tab for each environment.

Each environment has its own names, databases and private network ([#616](https://github.com/D2LE2/norix/issues/616)):

- `web` can be in Production and in Staging at the same time.
- An app reaches only the databases of its environment by their name. Internal names are `<app>.<project>.norix.internal` in Production and `<app>.<environment>.<project>.norix.internal` in the others.
- A port that an app publishes on its server is still open to everything that reaches that server. To limit where an app connects, see [Networks](./network.md).
- [Compose apps](./compose-stacks.md) belong to one environment too. The ones from before 1.0.0 are in Production. Update the agents: an old one puts a new Compose app in the network of Production.

**Environments created before this version** keep sharing the network of Production, so nothing stops working when you update. Their databases are now in Production. Two environments that share a network cannot have an app with the same name. To separate one, create a new environment and move its apps there. The agent of each node must also be updated.

### Copy an app to another environment

In the app, open the menu next to **Deploy** and select **Duplicate in another environment**. Choose the environment and the name.

- It copies the image or repository, the port, the memory, the replicas, the health check, the internet limit and the volumes, which are empty.
- It does not copy domains, data or shared variables. The copy uses the shared variables of its own environment.
- The window lists the variables that are copied with their value. Uncheck the ones that must be different, such as `DATABASE_URL`.
- The copy stays stopped until you deploy it, so you can review its variables first.

To delete an empty environment, open **Danger zone** in the project; `production` always stays.

See also: [getting started](./getting-started.md), [variable stores overview](./variable-stores.md).

## Variable scopes

| Layer | Where you edit | Who sees it |
|-------|----------------|-------------|
| Organization | Team & access → Organization shared variables | Whole tenant |
| Team | Team detail → Team shared variables | That team |
| Project | Project → **Shared variables**, for *every app of the project* | That project |
| Environment | Project → **Shared variables**, for *the apps of* that environment | That env only |
| App private | App edit → env editor (`env_vars`) and optional app store | One app |
| Explicit refs | App edit → **Shared variable refs** | Opt-in keys from upper scopes |

## Merge order (later wins)

When the panel builds agent desired state (`ResolveWorkloadEnv`):

1. organization  
2. team  
3. project  
4. environment  
5. app private store  
6. explicit `workload_variable_refs` (optional alias becomes the env key)  
7. app `env_vars` (UI private editor)

An app always receives levels 1 to 5. A reference (6) is only needed to give a variable another name, or to make it win. It can only point to the organization, team, project or environment of the app.

Set `NORIX_ENV_STRICT=1` on the panel to **refuse a deploy** when the same key appears in two layers with different values (the same value is allowed).

If a variable cannot be used (a conflict in strict mode, or a value saved with another `NORIX_BUILD_SECRETS_KEY`), only that app waits. Its page says which variable it is, its current containers keep running, and the other apps of the node are not affected.

**Go back to this version** restores the variables of that version as private variables of the app, so they win over the shared ones from then on.

## Secrets

- Values with `is_secret` are AES-GCM encrypted at rest (`NORIX_BUILD_SECRETS_KEY`).
- List/Get APIs return `********` for secrets; Reveal is owner/admin and audited.
- Shared refs never copy the secret into the app row — they point at the store entry.

## Usage

Team & access → **Shared variables** shows aggregate counts (keys by scope, refs, apps with refs, top keys, unused keys) **without** secret values.

## Threat notes (operators)

- Treat `NORIX_BUILD_SECRETS_KEY` like a KMS key; rotate with downtime planning.
- Prefer shared refs over duplicating secrets into every app.
- Members can list keys; only mutators write; plaintext reveal is audited.
- Do not put secrets in compose git repos when a scoped store or ref will do.

## Related

- Spanish: [es/environments-variables.md](./es/environments-variables.md)
- Schema / ADR: [ADR-007](../adr/ADR-007-scoped-variable-stores.md)
- Short store notes: [variable-stores.md](./variable-stores.md)
