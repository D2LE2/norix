# Projects & workloads

## Projects

A **project** groups related apps (workloads) under your organization.

1. Open **Projects**
2. Create a project (name)
3. Open it to manage workloads

### Environments (#223)

Hierarchy: **Project → Environment → Application**.

Each project has at least one **environment** (default slug `production`). Use environments to separate staging, preview, or production apps without duplicating projects.

- **Switcher** — On the project detail page, tabs filter the application list by environment.
- **New application** — Created in the currently selected environment.
- **Add environment** — Name only; the API derives a URL-safe slug (unique per project).
- **Delete** — Only when the environment has no applications (non-`production` environments).

Each environment has its own [shared variables](./environments-variables.md), and each application its own private ones.

## Workloads (applications)

A **workload** is a deployable unit: container image, Git-built image, Compose service, or other runtime.

Typical fields:

- name
- image (for image deploys)
- env vars
- memory limit of each replica, in MB (512 by default, 64 at least); a change is applied on the next deploy
- server: **Automatic** spreads the replicas; a chosen server gets all of them while it is online and has room, and otherwise they go to another one. They come back to it on the next deploy, not before
- ports

With several replicas, the workload page lists the server, the state and the address of each one.

From the workload view you can **Deploy**, view logs, assign domains, trigger **Deploy from Git** when configured, open **Deployments** to roll back (see [Release history & rollback](./releases-rollback.md)), and set **Update strategy** in **Configuration** ([Rolling updates](./rolling-updates.md)).

### Environment variables (dashboard)

1. **Create** — Project → **New resource** (image or Git) → **Environment variables** → **Add** → key/value (e.g. `FOO` / `secret`) → Create.
2. **View** — Application → **General** lists keys with values masked as `********` (never plaintext).
3. **Edit** — Application → **Environment variables** → change a value or leave `********` to keep the current secret → **Save changes**. Remove a row to delete that key.

Values are stored encrypted at rest; the API merge treats `********` as “unchanged”.

**Import `.env`** — **Import .env** merges keys into the editor (then Save).

**Reveal** — owner/admin only; loads plaintext into the editor and writes `workload.env_revealed` to the audit log. Confirm before revealing.

## Lifecycle tips

- Prefer small, reviewable env changes; avoid putting secrets in Git (use build secrets / env in the UI when available).
- Workload **env vars are encrypted at rest** (AES-GCM, `NORIX_BUILD_SECRETS_KEY`). API/UI responses mask values as `********`. Agents still receive plaintext when applying containers. See [S7 operations](../runbooks/S7_OPERATIONS.md) for key rotation.
- Before removing a node, **drain** it so replicas move (Nodes). Workloads with [persistent volumes](./volumes.md) stay pinned; drain only warns.
- **Delete** keeps the application in the list until its server confirms that the container is gone: see [Deploying](./deploying.md#delete).
