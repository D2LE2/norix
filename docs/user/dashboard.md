# Dashboard

After you sign in, you land on **Home**. The menu on the left changes with the page: inside a project, an app or a server, it shows the sections of that resource and a link to go back.

| Where | Item | What it is for |
|---|---|---|
| Always in view | **Home** | Summary: nodes connected, apps, use of memory and processor |
| | **Projects** | Your projects, environments and apps |
| | **Nodes** | Your servers: add a node, pause it, empty it, **Update agent** |
| | **Domains** | Names, routes and HTTPS |
| | **Databases** | PostgreSQL, MySQL and Redis managed by Norix |
| | **Backups** | Copies of the database of Norix itself |
| Inside **More** | **Services** | Ready-made apps: [app templates](./app-templates.md) |
| | **Previews** | One deploy per pull request |
| | **Sandboxes** | Temporary environments: [guide](./sandboxes.md) |
| | **Runtimes** | Wasm functions |
| | **Networks** | Private network between servers |
| | **Observability** | Metrics and alerts |
| At the bottom | **Team & access** | People, teams, SSO and access tokens |
| | **Notifications** | Where each project sends its messages |

The menu says in red how many apps and domains are failing, and how many nodes are connected.

Your account is at the bottom of the menu, on every page: theme, language, sign out, and the version of the **panel**. The version of each agent is in **Nodes**.

To create an app or a database, use **New resource** in **Home**, **New resource** inside a project, or the search.

## Inside an app

| Section | What it has |
|---|---|
| **General** | State, address, server, volumes and the names of the variables |
| **Deployments** | Previous versions, and **Go back to this version** |
| **Build logs** | Output of the builds from Git |
| **Terminal** | A shell in the container, if [it is turned on](./web-shell.md) |
| **Configuration** | Image, port, replicas, update strategy, probes, volumes and webhook |
| **Environment variables** | Private values, and links to shared ones |

## Language

Change between English and Spanish in the sign-in page or in the user menu. The browser remembers it. Some texts inside the configuration forms are still in English ([#317](https://github.com/D2LE2/norix/issues/317)).

## Useful to know

- **Ctrl+K** (⌘K on macOS) opens the search. It finds apps, databases, projects, servers, domains and pages, and the sections of an app: write `logs shop` to go to the logs of `shop`. Accents do not matter.
- Actions that delete or replace something always ask first.
- Never publish a key to add a node in a screenshot.
- If the charts are empty, wait about 10 seconds for the first data of the agent.
