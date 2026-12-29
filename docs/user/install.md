# Install Norix

Norix has two parts. The **panel** is the panel and the API. The **agent** runs on every server that runs your apps. One server can have both.

## What you need

- A Linux server (amd64 or arm64) with root access. A normal Ubuntu or Debian server is the best choice.
- About 2 GB of memory and 10 GB of free disk. Builds need more.
- Port `8000` free for the panel, and `80` and `443` for your apps.
- A domain name, if you want HTTPS.

> This is a release candidate. Try it on a new server, not on one that already runs something important.

## Choose how to install it

| | With Docker | Without Docker (bare) |
|---|---|---|
| What runs | Panel, Postgres and agent, in containers | The panel as a service of the system, and the Postgres of your distribution |
| Runs apps | Yes, on the same server | After you [add a server](./nodes-agents.md) with Docker |
| Without apps on this server | Add `--hosted`: [hosted mode](./hosted-mode.md) | The default, until you add an agent. To enforce it: [hosted mode](./hosted-mode.md) |
| Needs | Docker. The installer adds it if it is missing | systemd |

## Install with Docker

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh | sudo bash
```

The first time it builds the images on your server, so it takes several minutes.

With a domain and HTTPS for the panel (the DNS record must point to the server first):

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh \
  | sudo bash -s -- --panel-domain norix.example.com --acme-email you@example.com
```

## Install without Docker

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh | sudo bash -s -- --mode bare
```

It downloads the program from the release, and checks its SHA256 sum and its signature before it runs it. In a container or a machine without systemd, add `--supervise none`.

## What the installer does

1. Copies the source code of the version to `/data/norix/source`.
2. Creates the passwords and the encryption key. With Docker they are in `/data/norix/source/.env`; without it, in `/etc/norix/control-plane.env`. **Keep a copy of that file in another place**: without it you cannot read your secrets again.
3. Starts Postgres and the panel, and waits until the panel answers.
4. Prints the address of the panel and the **installation token**.

You can run the same command again. It keeps your settings.

## Change a setting

Write the variable in the settings file, and start Norix again:

```bash
# Docker: /data/norix/source/.env
cd /data/norix/source
sudo docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml up -d

# Without Docker: /etc/norix/control-plane.env
sudo systemctl restart norix-control-plane
```

If the panel has its own domain, add `-f deploy/norix/docker-compose.panel-tls.yml` after the first `-f` file.

With Docker, the same file has the settings of the agent of this server. A setting that is the path of a file, such as `NORIX_TLS_CERT`, also needs that file inside the container.

## Check that it works

```bash
curl -sf http://127.0.0.1:8000/healthz
```

Then open the address the installer printed and create the first admin with the installation token: [first steps](./getting-started.md).

If you have no HTTPS yet, open the panel through a tunnel, so that your password does not travel in the clear:

```bash
ssh -L 8000:127.0.0.1:8000 user@YOUR_SERVER
# then open http://127.0.0.1:8000
```

## Read the script first

The script is [`get-norix.sh`](../../scripts/get-norix.sh). The copy on the site is the same file, with the version of the last release. To look at it before you run it:

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh -o install.sh
less install.sh
sudo bash install.sh
```

To install another version, use `sudo NORIX_REF=v1.0.0 bash install.sh`, with the tag you want.

## Next

- [First steps](./getting-started.md): create the admin and deploy an app.
- [Add servers](./nodes-agents.md).
- [HTTPS for the panel](./production-tls.md).
- [Update and uninstall](../UPDATE_AND_UNINSTALL.md).
