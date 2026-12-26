# From an empty server to your first app

Install Norix, deploy an app, give it a domain with HTTPS, undo a bad deploy, and delete everything. It takes about 20 minutes. You need version **1.0.0-rc.1** or later.

**You need**

- A Linux server (amd64 or arm64) with 2 GB of memory or more, a public IP address and root access. Norix itself uses [less than 100 MiB](./footprint.md); the first installation also builds two images.
- Ports **80** and **443** open, and free on the server.
- Two DNS names that point to the server, for example `norix.example.com` for the panel and `web.example.com` for the app.

## 1. Install

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-rc.1/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0-rc.1 bash -s -- \
      --panel-domain norix.example.com --acme-email you@example.com
```

The installer adds Docker if it is missing, and starts Norix, PostgreSQL, the agent and the proxy. At the end it prints the address and an **installation token**. Check that it answers:

```bash
curl -sf https://norix.example.com/healthz
```

If the certificate is not ready, wait a minute and see [Troubleshooting](./troubleshooting.md#dns--tls-issues).

## 2. Create the first administrator

Open `https://norix.example.com`, write your email, a password of 12 characters or more, and the installation token. The token stops other people from taking the account before you. If you lost it, see [Getting started](./getting-started.md#1-first-admin).

In **Nodes**, the server must be **connected** with **Docker = yes**. The agent can need a minute.

## 3. Deploy an app

1. **Projects** → **New project** → write a name.
2. **New resource** → **Docker image** → **Configure**.
3. Name `web`, image `nginx:1.29-alpine`, port `80` → **Create**.
4. If the app does not start by itself, select **Deploy**. Wait for `running`.

To deploy your own code, choose **Public Git repository**: see [Deploying](./deploying.md#deploy-from-git).

## 4. Add a domain

1. **Domains** → **Add domain**.
2. Choose the project and the app, and write `web.example.com`.
3. The state changes from `provisioning` to `active`. The certificate comes from Let's Encrypt.

```bash
curl -I https://web.example.com     # HTTP/2 200
```

## 5. Change it, and go back

1. Open the app → **Configuration**, change the image to `nginx:1.29-alpine-slim`, save and **Deploy**. The old container answers until the new one is ready.
2. Open **Deployments**, choose the previous one and select **Go back to this version**.

Use a new tag or a digest for each version. Norix does not download again a tag that it already has, such as `latest` ([#373](https://github.com/D2LE2/norix/issues/373)).

## 6. Make a backup

**Backups** saves the data of Norix: users, projects and settings. It does **not** save the volumes or the databases of your apps: see [Volumes](./volumes.md) and [Databases](./databases.md#backups). Copy the `.env` file of the installation to another place too. Without its keys, a backup cannot show your secrets.

## 7. Delete

Open the app → **Delete**. It stays in the list as `deleting` until the server confirms that the container is gone. Its domain goes too. Then you can delete the project.

To check that nothing is left:

```bash
docker ps -a --filter name=norix- --format '{{.Names}}'
```

You see only the containers of Norix itself.

To remove Norix from the server: [Update and uninstall](../UPDATE_AND_UNINSTALL.md).

## Next

- More servers: [Nodes & agents](./nodes-agents.md)
- Deploy on every push: [GitHub webhook](./deploying.md#github-push-webhook)
- What is stable and what is not: [maturity table](../../VISION.md#3-honest-status-feature-maturity)
