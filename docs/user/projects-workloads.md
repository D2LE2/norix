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

### List and map

Under the environments, choose **List** or **Map**. The map joins the domains, the apps and the databases of the environment, with the state of each one, and each box goes to its page. On a phone, each app is a chain with its domain over it and its database under it.

- A line joins an app and a database when the app keeps the address of the database in a variable, also a shared one. Norix compares the whole name of the server. The values never leave the panel.
- A dashed red line is a domain that does not open, and its box says why.
- A database that no app uses says so. Compose apps and scheduled jobs are there too, without lines to a database.
- The map only shows. To join an app and a database, use [Connect to an app](databases.md#connect-an-app).

From a program: `GET /api/projects/<id>/connections` returns the pairs of ids.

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

### What it uses

The summary of an app and of a database has **Use**: the processor, as a part of its server, and the memory, during the last hour. Put the pointer on a graph, or use the arrow keys, to see each minute. The same numbers are in a table.

- With several replicas, you see the one that uses most.
- The memory is the one of `docker stats`: the files that the system can forget do not count.
- A minute without data is a gap in the line, and not a zero. An app that is stopped or asleep has no graph.
- With 90 % of its memory or more, the page says **It has little memory left**. An owner or an administrator can press **Give it more memory**: the app is deployed with the new limit. The window says how much memory of the server nobody reserved.
- What has no limit, like a [database](databases.md#its-memory) until you set one, is compared with the memory of its server and has no warning.

The data arrives about a minute after the app starts, and stays for two hours. If the page says that a server does not send it yet, [update its agent](nodes-agents.md#update-agents). A Compose app shows [the sum of its services, and each one](compose-stacks.md#what-it-uses).

From a program, with a token: `GET /api/apps/<id>/usage`, `GET /api/databases/<id>/usage` and `GET /api/compose/<id>/usage`. The memory is in bytes.

## Lifecycle tips

- Prefer small, reviewable env changes; avoid putting secrets in Git (use build secrets / env in the UI when available).
- App **env vars are encrypted at rest** (AES-GCM, `NORIX_BUILD_SECRETS_KEY`). API/UI responses mask values as `********`. Agents still receive plaintext when applying containers. See [S7 operations](../runbooks/S7_OPERATIONS.md) for key rotation.
- Before removing a node, **empty** it so replicas move (Nodes). Apps with [persistent volumes](./volumes.md) stay pinned; emptying the node only warns.
- **Delete** keeps the app in the list until its server confirms that the container is gone: see [Deploying](./deploying.md#delete).
