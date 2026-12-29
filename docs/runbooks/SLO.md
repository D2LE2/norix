# Service objectives of the panel

[Español](./SLO.es.md)

An objective says how well Norix must work before somebody has to look. These are the ones that we propose for one installation. Change them if your needs are different, and change the rules with them.

The apps do not depend on the panel: when it is down, they keep answering. These objectives are about managing them.

| What we measure | Objective | Window | Metric |
|---|---|---|---|
| Requests to the API that do not fail because of the panel (5xx) | 99.5% | 30 days | `norix_http_requests_total` |
| Requests to the API that take less than one second | 99% | 30 days | `norix_http_request_duration_seconds` |
| Deployments that work | 95% | 6 hours | `norix_deployments` |
| Nodes that are connected | 99.5% | 30 days | `norix_nodes` |
| Age of the last backup of the panel | less than 26 hours | now | `norix_panel_backup_age_seconds` |

## Turn on the alerts

1. Create a [personal access token](../user/access.md) that can only look, from an account with the **owner** or **admin** role. The requests to the API are of the whole panel, so members do not get them.
2. Add this to your Prometheus. The name of the job has to be `norix`:

   ```yaml
   rule_files: [slo-rules.yml]
   scrape_configs:
     - job_name: norix
       scheme: https
       metrics_path: /metrics
       authorization: { credentials_file: /etc/prometheus/norix-token }
       static_configs: [{ targets: ["panel.example.com"] }]
   ```

3. Copy [`deploy/prometheus/slo-rules.yml`](../../deploy/prometheus/slo-rules.yml) next to it.

`severity: page` needs somebody now. `severity: ticket` can wait until tomorrow. The first two objectives use the speed of the errors: 14.4 times too fast spends the errors of a month in two days, and 6 times, in five days. CI breaks each objective on purpose and checks that its alert fires.

Prometheus has to be on another server. If it is on the server of the panel, it goes down with it.

## Availability of the API

Formula: `1 - requests with 5xx / all requests`. Alerts: `NorixPanelDown`, `NorixApiErrorsFast`, `NorixApiErrorsSlow`.

1. Open `/healthz`. If it does not answer, look at the panel: `docker logs --tail 100 norix-control-plane-1` or `journalctl -u norix-control-plane -n 100`.
2. If the panel says that it cannot reach the database, look at PostgreSQL and at the free space: `df -h`.
3. If it started after an update, go back: [`UPGRADE.md`](../UPGRADE.md).
4. If the server is lost: [`DISASTER_RECOVERY.md`](./DISASTER_RECOVERY.md).

## Speed of the API

Formula: `requests under 1 second / all requests`. The connections that stay open, such as logs and terminals, do not count. Alerts: `NorixApiSlowFast`, `NorixApiSlowSlow`.

1. Look at the processor, the memory and the disk of the server: `docker stats --no-stream`, `df -h`. A build on the same server is the usual cause.
2. Look for slow queries: `select now()-query_start, left(query,80) from pg_stat_activity where state='active' order by 1 desc;`

## Deployments that work

Formula: `deployments that ended well / deployments that ended`. Alert: `NorixDeploymentsFail`, with 3 failures or more, so one app with an error does not wake anybody.

1. Open the apps that failed and read their error. If it is the same one in all of them, the problem is not in the apps.
2. If the image cannot be downloaded, look at the registry and at the network of the node.
3. If all of them are on one node, look at its Docker and its disk, and stop new apps from going there: `norix nodes cordon NODE`.

## Connected nodes

Formula: `connected nodes / all nodes`. Alerts: `NorixNodeOffline`, `NorixNodesUnstable`.

1. In the node: `journalctl -u norix-agent -n 100` or `docker logs --tail 100 norix-agent-1`.
2. Check that the node reaches the panel: `curl -fsS https://panel.example.com/healthz`.
3. If the node does not come back, its apps move to another one, except those that have data on it: [`AGENT_CP_RESTART_ADOPT.md`](./AGENT_CP_RESTART_ADOPT.md).

## Backup of the panel

Formula: the time since the last backup that **Backups** made without an error. Alert: `NorixPanelBackupOld`.

Norix does not make this backup on its own. Make one in **Backups** and download it, or use the daily copy of [`DISASTER_RECOVERY.md`](./DISASTER_RECOVERY.md#every-day). Norix cannot see that copy: if you use it, remove this alert and watch the file that arrives at the other server.
