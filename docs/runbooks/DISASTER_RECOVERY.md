# The server of the panel is lost

[Español](./DISASTER_RECOVERY.es.md)

How to have the panel again on a new server, with a backup. The apps of the other nodes keep running meanwhile, and Norix does not restart them.

| | Objective | Why |
|---|---|---|
| **What you can lose** (RPO) | 24 hours | What changed in the panel since the last backup. With the daily copy below |
| **How long it takes** (RTO) | 1 hour | With a new server ready, these two files and this page. The drill measures only the part of Norix: seconds |

It does not bring back what was only on the lost server: its apps with volumes, and its databases without a copy in another place. For those, choose [a place outside for the backups](../user/ops.md#where-they-are-saved) and turn on the automatic ones.

## Every day

You need two files, and **neither can be only on the server of the panel**:

1. **The settings file**: `/data/norix/source/.env` with Docker, `/etc/norix/control-plane.env` without it. It has `NORIX_BUILD_SECRETS_KEY`: without that key nobody can read the variables and passwords of the backup. It changes little, so one copy in a password manager is enough.
2. **A backup of the panel.** Norix does not make it on its own. **Create a backup** in **Backups** also saves it [outside](../user/ops.md#where-they-are-saved), if you chose a place: then take it from the bucket, in `norix/managed/panel/`. You can also download it, or let another server take it every day. With Docker, in the crontab of that server:

   ```bash
   0 3 * * * f=/backups/norix-$(date +\%F).sql; ssh root@panel.example.com 'docker exec norix-postgres-1 pg_dump -U norix --no-owner --no-acl norix' > $f.part && mv $f.part $f
   ```

A backup has the data of all the users. Keep it where only you can read and change it, away from the settings file: the restore runs what the file says. The panel does not use a file of the bucket that somebody changed, but on a new server only you can know that it is the good one.

## Recover the panel

1. **Be sure that the old server does not come back.** Turn it off. Two panels with the same nodes give them different orders.
2. On the new server, put the settings file in its place and install the same version as before:

   ```bash
   install -D -m 600 saved.env /data/norix/source/.env      # with Docker
   install -D -m 600 saved.env /etc/norix/control-plane.env # without Docker

   curl -fsSL https://d2le2.github.io/norix/install.sh -o install.sh
   NORIX_REF=v1.0.0 bash install.sh --mode docker         # or --mode bare
   ```

   The panel starts empty. **Do not create an account.**
3. Restore the backup. With Docker:

   ```bash
   docker stop norix-control-plane-1
   cd /data/norix/source
   docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml \
     run --rm -v /root/panel.sql:/restore/panel.sql:ro control-plane restore /restore/panel.sql
   docker start norix-control-plane-1
   ```

   Without Docker:

   ```bash
   systemctl stop norix-control-plane
   (set -a; . /etc/norix/control-plane.env; norix-control-plane restore /root/panel.sql)
   systemctl start norix-control-plane
   ```

   If the database already has a panel with data, it stops and changes nothing. `--force` replaces it.
4. **Send the address of the panel to the new server** in your DNS. The nodes look for it at the address that they had. If you used an IP address and it changed, change `NORIX_CONTROL_PLANE_URL` in each node and restart its agent.
5. Sign in with your account of always. In **Nodes**, each one connects on its own, with the credentials that it already had. You do not add them again.

## Finish

1. **Apps newer than the backup** are still running, but the panel does not know them, and they keep their port. In each node, look for the containers that are not in the panel:

   ```bash
   docker ps --filter label=norix.workload_id --format '{{.CreatedAt}}  {{.Names}}  {{.Image}}  {{.Label "norix.workload_id"}}'
   ```

   Create the app again in the panel, and then delete the old container with `docker rm -f`. If a new app says `port is already allocated`, this is why.
2. **The lost server is still in Nodes**, offline. In about a minute its apps without data move to the other nodes on their own. What had its data there does not move: create it again from its own backup, and delete the old one. Then [remove the node](../user/nodes-agents.md).
3. If the new server also runs apps, it is a new node, because the token of the settings file was already used. Add a node in the panel, write its token in `NORIX_JOIN_TOKEN` of the `.env`, and run the installer again.
4. Deploy one app that has a secret variable. If it works, the key is the right one.
5. Make a backup, and take it out of the server.

## Practice it

If you have never restored it, you do not have a backup. Do it twice a year, on a spare server and without step 4, so that your nodes do not see it.

The same steps run in CI, with two servers, three apps and a database:

```bash
test/smoke/disaster-recovery.sh
```

It deletes the panel, its PostgreSQL and its backups, and fails if an app restarts, if data or a variable is missing, or if it takes more than two minutes. The steps with the installer and Docker are in `test/smoke/install-domains.sh`.

## The drill of 2026-12

- **What**: on 2026-12-28 we destroyed the panel, PostgreSQL and the local backups of a test installation on purpose. One machine, with a second server in a container that has its own Docker. It was **not** done on real servers of a provider yet: that is part of the last check before 1.0.0.
- **Affected**: nobody. The apps answered all the time, and no container restarted.
- **Data lost**: one app, created after the backup. The database, the variables and the accounts were complete.

| Time since the failure | What |
|---|---|
| 0 s | Panel, PostgreSQL and backups deleted |
| 3.2 s | We check that the apps still answer |
| 4.7 s | New PostgreSQL |
| 6.3 s | Backup restored |
| 7.3 s | The panel answers |
| 7.4 s | The two servers are connected |
| 7.5 s | Apps and database as before |

**What went well**: the nodes came back on their own, and nothing had to be deployed again.

**What did not**, and what changed:

| What we found | Change |
|---|---|
| On a new server there was no way to restore: the panel only restores backups that are in its own list | The command `norix-control-plane restore` |
| An app newer than the backup keeps its port, and a new one failed with `port is already allocated` | The first step of [Finish](#finish). Norix does not delete containers that it does not know, because they can be of a person |
| Norix does not make the backups of the panel on its own, nor take them out of the server | The daily copy of this page, and an alert when the last one is old |
