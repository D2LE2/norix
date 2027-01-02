# Dashboard

After you sign in, you land on **Home**. The menu on the left changes with the page: inside a project, an app or a server, it shows the sections of that resource and a link to go back.

| Where | Item | What it is for |
|---|---|---|
| At the top | **Home** | Your projects and nodes, what needs your attention, and the last deployments |
| | **Projects** | Your projects. Each one has a tab for each environment, and one table with its apps, databases and Compose apps |
| | **Databases** | PostgreSQL, MySQL, MariaDB and Redis managed by Norix |
| | **Domains** | Names, routes and HTTPS |
| **Infrastructure** | **Nodes** | Your servers: connect a node, see what it runs, empty it, update it |
| | **Backups** | Copies of the database of Norix itself |
| | **Networks** | What each app can reach on the internet, and the connection between servers |
| | **Metrics** | What the nodes and the apps used in an hour, a day or 7 days, what failed and a search in the logs |
| **Organization** | **Team & access** | People, teams, SSO and access tokens |
| | **Notifications** | Where Norix writes when something fails |
| **Tools** | **Services** | Ready-made apps: [app templates](./app-templates.md) |
| | **Previews** | A temporary copy of the app for each pull request: [guide](./previews.md) |
| | **Sandboxes** | Temporary environments: [guide](./sandboxes.md) |
| | **Wasm functions** | Small programs in one file: [guide](./wasm.md) |

The menu says in red how many apps and domains are failing, and how many nodes are connected.

Your account is at the bottom of the menu, on every page: theme, language, sign out, and the version of the **panel**. The version of each agent is in **Nodes**.

To create an app or a database, use the **+** of a project in **Home**, **New resource** inside a project, or the search.

**Projects**, **Nodes**, **Domains** and **Databases** show 25 rows in each page, or the number that you choose. From six rows on, a box looks for a text in the whole list and not only in the page.

## What is running now

While something takes time, a circle turns at the top right of **every page**, with the number of tasks. Click it to see each one, where it happens and what it does now, and click a task to open its page. It shows:

- deployments, and apps that are being deleted;
- a node that is being emptied, with the apps that are left, and each app that moves to another node;
- backups and restores, of a database, of a volume and of the panel;
- databases and domains that you have just created.

It turns green when everything ends. If something fails it turns red, says why, and stays red until you open that task. Failures of the last 24 hours are kept.

Apps with volumes and databases do not leave a node when you empty it, because their data is there. The task says which ones.

Programs can read the same list with `GET /api/tasks` and an access token.

## Metrics

Choose **1 hour**, **1 day** or **7 days**. The choice is in the address, so you can send it to another person. The hours are the ones of your browser.

**Metrics** has a card for each node, with its processor and its memory: what it uses now, and the highest value with its moment. Move the pointer over the line, or use the arrow keys, to read each point: a minute, a quarter of an hour or an hour. When the node did not answer, the line has a gap and a sentence says between which hours. A node that is off keeps its line.

- **Apps that use the most memory** has five at most, also databases and Compose apps, with the highest use of each one. A Compose app is the sum of its services. **Little memory** means that it reached 90 % of its limit or more; in a Compose app, that one of its services did in the last hour. To see one of them and give it more, open it: [What it uses](projects-workloads.md#what-it-uses).

- **What failed** lists the last deployments, nodes and automatic backups that failed in 7 days.
- **Search in the logs** looks for a text in every app at the same time. Norix keeps the last lines of each app: see [log retention](ops.md#log-retention).

After an update to this version, the page says since when there is data: Norix did not keep it before.

The panel keeps every sample for two hours, and one summary for each quarter of an hour, with its average and its real highest value, for 7 days. With 10 nodes and 100 apps that is about 25 MB in PostgreSQL. For more time, read `GET /metrics` with Prometheus, or [send the metrics outside](log-drains.md).

From a program: `GET /api/metrics?period=hour`, `day` or `week`.

## Inside an app

| Section | What it has |
|---|---|
| **Summary** | Address, next steps, the node of each replica and the last deployments. If the last one failed, why, and how to correct it |
| **Deployments** | Each version, how it went, and **Go back to this version**. For an app from Git, the log of the build |
| **Log** | What the app writes, live, with a search |
| **Variables** | Private values, and links to shared ones |
| **Domains** | The names that open the app |
| **Volumes** | The folders that keep their files, and their backups |
| **Terminal** | A shell in the container, if [it is turned on](./web-shell.md) |
| **Settings** | Image or repository, port, replicas, memory, node, health check, webhook, and how to delete the app |

## Language

Change between English and Spanish in the sign-in page or in the user menu. The browser remembers it.

## Useful to know

- **Ctrl+K** (⌘K on macOS) opens the search. It finds apps, databases, projects, servers, domains and pages, and the sections of an app: write `logs shop` to go to the logs of `shop`. Accents do not matter.
- Actions that delete or replace something always ask first.
- Never publish a key to add a node in a screenshot.
- If the charts are empty, wait about 10 seconds for the first data of the agent.
