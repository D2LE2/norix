# Dashboard

After you sign in, you land on the **Dashboard**. The menu on the left changes with the page: inside a project, an application or a server, it shows the sections of that resource and a link to go back.

| Group | Item | What it is for |
|---|---|---|
| | **Dashboard** | Summary: servers online, applications, use of memory and processor |
| | **Projects** | Your projects, environments and applications |
| Infrastructure | **Nodes** | Servers: join tokens, cordon, drain, **Update agent** |
| Infrastructure | **Networks** | Private network between servers |
| Infrastructure | **Domains** | Names, routes and HTTPS |
| Data | **Databases** | PostgreSQL, MySQL and Redis managed by Norix |
| Data | **Backups** | Copies of the database of Norix itself |
| Platform | **Services** | Ready-made applications: [app templates](./app-templates.md) |
| Platform | **Previews** | One deploy per pull request |
| Platform | **Sandboxes** | Temporary environments: [guide](./sandboxes.md) |
| Platform | **Runtimes** | Wasm functions |
| Observe | **Observability** | Metrics |
| Organization | **Team & access** | People, teams, SSO and access tokens |
| Organization | **Notifications** | Where each project sends its messages |

The top bar has **New resource** and the alerts. The user menu, at the bottom, has the language, the theme and sign out. The version under the logo is the one of the **control plane**; the version of each agent is in **Nodes**.

## Inside an application

| Section | What it has |
|---|---|
| **General** | State, address, server, volumes and the names of the variables |
| **Deployments** | Previous versions, and **Roll back** |
| **Build logs** | Output of the builds from Git |
| **Terminal** | A shell in the container, if [it is turned on](./web-shell.md) |
| **Configuration** | Image, port, replicas, update strategy, probes, volumes and webhook |
| **Environment variables** | Private values, and links to shared ones |

## Language

Change between English and Spanish in the sign-in page or in the user menu. The browser remembers it. Some texts inside the configuration forms are still in English ([#317](https://github.com/D2LE2/norix/issues/317)).

## Useful to know

- **Ctrl+K** (⌘K on macOS) searches pages, projects, applications and servers.
- Actions that delete or replace something always ask first.
- Never publish a join token in a screenshot.
- If the charts are empty, wait about 10 seconds for the first data of the agent.
