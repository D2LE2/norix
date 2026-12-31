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
| Ready-made services | 7, and CI starts each one every night | A [much larger library](https://coolify.io/docs/services/introduction) |
| Private repositories | A [connected account](./git-providers.md) of GitHub, GitLab or Gitea, or a [deploy key](./deploy-keys.md) for each app ([#328](https://github.com/D2LE2/norix/issues/328)) | [Deploy key or GitHub App](https://coolify.io/docs/applications/ci-cd/github/setup-app) |

## Why only a few services

Each service of the catalog has a fixed version, asks for its passwords, keeps its data in a volume and is started every night in CI. A long list without that would promise more than we can check. For any other program, use its image or its Compose file: **New resource** accepts both. New ones come in groups ([#329](https://github.com/D2LE2/norix/issues/329)), and you can [add one](./app-templates.md#add-a-template).

## Which one to choose

- **Coolify**, if you want a large catalog, or a project with years of use and a large community.
- **Norix**, if you have several servers and want it to choose where each app goes and to move them when one goes down, or if several teams share the panel and their data must be kept apart by the database itself.

Some parts of Norix are in beta. The [table of what is ready](../../VISION.md#3-honest-status-feature-maturity) says the state of each part, and the [full comparison](../../VISION.md#4-how-we-compare-nov-2026) includes other products.

## Names

Coolify is a name of its owners. Norix is another project: it has no relation with them, and it does not use their code or their design.
