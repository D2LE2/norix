# Hosted mode

With hosted mode, the panel **runs nothing from its users on its own server**: no apps, builds, databases, Compose apps or sandboxes. All of it goes to the nodes that you connect.

Use it when the panel is on one server and the apps on others, or when you manage the panel for other people. The code of an app then never shares a server with the database and the keys of Norix.

It is off by default. With one server, leave it off: the panel and the apps need to be on the same one.

## Turn it on

With Docker, run the installer again with `--hosted`. It also works for a new installation:

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh | sudo bash -s -- --hosted
```

The installer writes `NORIX_HOSTED_MODE=1` in the settings file, removes the agent of this server and adds `docker-compose.hosted.yml`. The next updates keep it. If you start Compose by hand, add that file too:

```bash
cd /data/norix/source
sudo docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml \
  -f deploy/norix/docker-compose.hosted.yml up -d
```

If the panel has its own domain, `docker-compose.panel-tls.yml` goes before `docker-compose.hosted.yml`.

Without Docker, write `NORIX_HOSTED_MODE=1` in `/etc/norix/control-plane.env` and run `sudo systemctl restart norix-control-plane`.

Then [connect a node](./nodes-agents.md) from another server. **Do not install an agent on the server of the panel**: Norix knows the one of its installer, but it cannot know that another one is on the same server.

## If this server already has apps

Move them first, or they stay without Norix:

1. Connect the other node.
2. In **Nodes**, open the node of this server and empty it. Apps without data move. A database, or an app with a volume, does not: make a copy and restore it on the other node.
3. Turn on hosted mode.

If something is still there, the panel says it in **Home** and in its log, and **does not delete it**. The containers keep running, but Norix no longer watches them, and the proxy of this server only serves the panel, so their domains close.

To go back, set `NORIX_HOSTED_MODE=0` in the settings file and run the installer again. The node of this server comes back paused: open it in **Nodes** and choose **Use again**.

## What the panel runs

| | Hosted mode off | Hosted mode on |
|---|---|---|
| Apps, databases, Compose apps, functions | On the nodes. The installer makes this server one of them | Only on other nodes |
| Builds, and copies of the repositories to build | On the nodes | Only on other nodes |
| **See its services**, before deploying a Compose file | The panel copies the repository and reads the file | Refused. You can deploy without it |
| Sandboxes | On the Docker of the panel, if it has access | Refused, until they can run on the nodes ([v1.1.0](https://github.com/D2LE2/norix/milestone/4)) |
| `NORIX_EMBEDDED_RUNTIME` | The panel starts containers itself | Ignored |
| Web terminal | On the node. The panel only passes the text | The same |
| Push webhooks and previews of pull requests | The panel reads the message and asks a node for the build. It runs no code | The same |
| Backups of the panel | `pg_dump` and `psql`, on its own database | The same. They need no access to Docker |
| Backups of databases | On the node of the database | The same |
| Updates of Norix | The command that an administrator writes on the server | The same |

## Check it

```bash
curl -s http://127.0.0.1:8000/status | grep -o '"hosted":[a-z]*'   # "hosted":true
docker ps --filter name=norix-agent                                  # nothing
```

## Related

- [The Docker socket](./docker-socket.md)
- [Nodes & agents](./nodes-agents.md)
