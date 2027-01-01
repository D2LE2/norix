# New resource: Norix and Coolify

**Español:** [Nuevo recurso: Norix y Coolify](./es/new-resource-vs-coolify.md)

If you know Coolify, creating something in Norix will look familiar. This page says what is alike, what is different on purpose, and what Norix does not have yet. Checked against the [Coolify docs](https://coolify.io/docs) in December 2026: their product changes, so look there before you decide.

## What is alike

In both, you open a project, create a resource, choose what it is, fill in a form and deploy it. The groups are the same: your code or an image, a database, or a ready-made service.

## What is different

| | Norix | Coolify |
|---|---|---|
| Start | One box: paste a link or an image and Norix knows what it is. Or choose from the list | Choose from the list |
| Where it runs | Norix chooses a node with room. You can choose one | You choose the server and the destination |
| The form | Two or three answers; the rest is under **More options** | See their guides |
| Database | PostgreSQL, MySQL, MariaDB and Redis. In the panel, with a backup every day unless you choose another schedule | [More engines](https://coolify.io/docs/databases/choose-a-database) |
| Ready-made services | 25, and CI starts each one every night | A [much larger library](https://coolify.io/docs/services/introduction) |
| Private repositories | A [connected account](./git-providers.md) of GitHub, GitLab or Gitea, or a [deploy key](./deploy-keys.md) for each app ([#328](https://github.com/D2LE2/norix/issues/328)) | [Deploy key or GitHub App](https://coolify.io/docs/applications/ci-cd/github/setup-app) |

## Apps that nobody visits

What the public documentation of each one said on 2027-01-01. "Not documented" means that we did not find it there, and not that it is impossible. We did not measure the others.

| | Norix | Coolify | Dokploy | OpenShip |
|---|---|---|---|---|
| An app stops without visits, and starts with the next one | [Yes](./idle-apps.md), in beta | Not documented in its pages about [scaling](https://coolify.io/docs/core/infrastructure/scaling/overview) and [settings of an app](https://coolify.io/docs/applications/configuration/advanced) | Not documented in its pages about [apps](https://docs.dokploy.com/docs/core/applications) and [their advanced settings](https://docs.dokploy.com/docs/core/applications/advanced) | [Yes](https://openship.io/docs/guides/sleep-mode-resources) |
| If you choose nothing | The app is always on | | | The app sleeps |
| How long without visits | You choose, from 1 minute to 24 hours | | | Not documented |
| Which apps | In a container, with one replica and no volume | | | The ones with a process, such as a server or an API |

What Norix takes to wake an app, and the memory that it leaves free: [measured](./footprint.md#apps-that-sleep-without-visits). If an app can never make a visit wait, leave it always on, in any of them.

## Why only a few services

Each service of the catalog has a fixed version, asks for its passwords, keeps its data in a volume and is started every night in CI. A long list without that would promise more than we can check. For any other program, use its image or its Compose file: **New resource** accepts both. New ones come in groups ([#329](https://github.com/D2LE2/norix/issues/329)), and you can [add one](./app-templates.md#add-a-template).

## Which one to choose

- **Coolify**, if you want a large catalog, or a project with years of use and a large community.
- **Norix**, if you have several servers and want it to choose where each app goes and to move them when one goes down, or if several teams share the panel and their data must be kept apart by the database itself.

Some parts of Norix are in beta. The [table of what is ready](../../VISION.md#3-honest-status-feature-maturity) says the state of each part, and the [full comparison](../../VISION.md#4-how-we-compare-nov-2026) includes other products.

## Names

Coolify is a name of its owners. Norix is another project: it has no relation with them, and it does not use their code or their design.
