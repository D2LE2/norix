# Projects & apps

## Projects

A **project** groups related apps (apps) under your organization.

1. Open **Projects**
2. Create a project (name)
3. Open it to manage apps

### Environments (#223)

Hierarchy: **Project → Environment → App**.

Each project has at least one **environment** (default slug `production`). Use environments to separate staging, preview, or production apps without duplicating projects.

- **Switcher** — On the project detail page, tabs filter the app list by environment.
- **New app** — Created in the currently selected environment.
- **Add environment** — Name only; the API derives a URL-safe slug (unique per project).
- **Delete** — Only when the environment has no apps (non-`production` environments).

Each environment has its own [shared variables](./environments-variables.md), and each app its own private ones.

## Apps (apps)

A **app** is a deployable unit: container image, Git-built image, Compose service, or other runtime.

Typical fields:

- name
- image (for image deploys)
- env vars
- memory limit of each replica, in MB (512 by default, 64 at least); a change is applied on the next deploy
- server: **Automatic** spreads the replicas; a chosen server gets all of them while it is connected and has room, and otherwise they go to another one. They come back to it on the next deploy, not before
- ports

The **Summary** of an app says where it opens, what to do next, which node each replica is on, and how the last deployments went. If a deployment fails, it says why and has the image to correct it there.

Each thing has its own page: **Deployments** to go back (see [Release history & going back to a version](./releases-rollback.md)), **Log** for what the app writes, **Variables**, **Domains**, **Volumes** and **Settings**. How to change to a new version is in **Settings** → **More options** ([Rolling updates](./rolling-updates.md)).

**Save and deploy** applies a change now. **Save changes** keeps it for the next deployment.

### Environment variables (dashboard)

1. **Create** — Project → **New resource** (image or Git) → **More options** → **Environment variables** → **Add** → key/value (e.g. `FOO` / `secret`) → **Deploy**.
2. **Edit** — App → **Variables** → change a value or leave `********` to keep the current secret → **Save and deploy**. Remove a row to delete that key.

Values are stored encrypted at rest; the API merge treats `********` as “unchanged”.

**Import `.env`** — **Import .env** merges keys into the editor (then Save).

**Show the values** — owner/admin only; shows the values in the editor and writes `workload.env_revealed` to the audit log. Confirm before revealing.

## Lifecycle tips

- Prefer small, reviewable env changes; avoid putting secrets in Git (use build secrets / env in the UI when available).
- App **env vars are encrypted at rest** (AES-GCM, `NORIX_BUILD_SECRETS_KEY`). API/UI responses mask values as `********`. Agents still receive plaintext when applying containers. See [S7 operations](../runbooks/S7_OPERATIONS.md) for key rotation.
- Before removing a node, **empty** it so replicas move (Nodes). Apps with [persistent volumes](./volumes.md) stay pinned; emptying the node only warns.
- **Delete** keeps the app in the list until its server confirms that the container is gone: see [Deploying](./deploying.md#delete).
