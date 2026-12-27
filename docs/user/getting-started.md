# Getting started

For the full path from an empty server, follow the [walkthrough](./walkthrough.md).

This page assumes that Norix is already installed and you can open the dashboard URL (for example `http://YOUR_IP:8000` or `https://norix.example.com`).

## 1. First admin

The installer prints a **link** at the end. Open it, and write your name, your email and a password: that account owns the panel. The link works once.

The link has the **installation token** after the `#`, so nobody else can take the account before you. If you open the panel without the link, it asks for the token. It is also in the panel log until the first admin exists:

```bash
# Docker (in the folder of the installation)
docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml logs control-plane | grep bootstrap_token
# Bare
journalctl -u norix-control-plane | grep bootstrap_token
```

The token is always required. In addition, bootstrap only works over **HTTPS** (trusted reverse proxy) or from a **loopback** client (`http://127.0.0.1:…`). From a public HTTP URL the API returns a clear error unless `NORIX_ALLOW_INSECURE_BOOTSTRAP=1` (labs / Docker one-click only — remove after TLS).

Secure options:

```bash
# SSH tunnel, then open http://127.0.0.1:8000
ssh -L 8000:127.0.0.1:8000 user@YOUR_HOST
```

Or put TLS in front of the panel — [Production TLS](./production-tls.md).

If you already have an account: **Login** with email/password (or SSO if your admin enabled OIDC — see [`AUTH_OIDC_TOTP.md`](../AUTH_OIDC_TOTP.md)).

## 2. Check the panel

- Menu: open your account, at the bottom, to see the version (from `/status`)
- Or: `curl -sf https://YOUR_CP/status` → `"status":"operational"`

## 3. Add a worker (if you need containers)

Git builds and image deploys need at least one node with **Docker** (or containerd) and a connected **agent**.

1. Open **Nodes**
2. **Connect a node**
3. On the worker host run the install command shown in the UI (or see [Nodes & agents](./nodes-agents.md))
4. Wait until the node is **connected** and **Docker = yes**

Without a schedulable runtime, Deploy / DeployFromGit stays pending or returns unschedulable.

## 4. Create a project and deploy

1. **Projects** → create a project
2. **New resource** → paste an image (for example `nginx:alpine`) or the link of a public Git repository
3. **Deploy**, and wait for `running`
4. Open the assigned URL / port, or attach a [domain](./domains.md)

Details: [Projects & apps](./projects-workloads.md) · [Deploying](./deploying.md)

## 5. Next steps

- TLS hostname → [Domains](./domains.md)
- Managed DB → [Databases](./databases.md)
- Backups → [Ops](./ops.md)
- Keep agents in sync → [Update](../UPDATE_AND_UNINSTALL.md)
