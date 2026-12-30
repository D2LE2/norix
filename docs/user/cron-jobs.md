# Scheduled jobs

A scheduled job runs a command at a time, and ends: a report every night, a cleanup every hour. Norix keeps how each run ended and what it wrote. Español: [es/cron-jobs.md](./es/cron-jobs.md).

## Create one

**New resource → Scheduled job**. Choose what it uses, write the command and choose how often. Below you see the next three times, in the time zone of your browser. **More options** has what to do if the previous one has not ended, if it fails, and its maximum time.

Its page has a summary with the next time and the last five runs, all the **Runs** with what each one wrote, its **Variables** and its **Settings**. At the top, **Pause** and **Run now**. If the last run failed, the page and **Home** say it. Only owners and admins can change a job; everybody in the organization can look at it.

## With the API

```bash
curl -sS "$NORIX/api/v1.JobService/CreateJob" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d '{
  "job": {
    "projectId": "…", "name": "nightly report",
    "workloadId": "…", "command": "bin/report --send",
    "schedule": "0 3 * * *", "timeZone": "Europe/Madrid"
  },
  "variables": {"MODE": "night"}
}'
```

| Field | What it does |
|---|---|
| `workloadId` | An app of the same environment. The job uses its image and receives its variables, and runs in its private network. It does not have its volumes |
| `image` | Another Docker image, instead of an app. It has 512 MB of memory |
| `command` | What you would write in a terminal. It runs with `/bin/sh`, so the image needs it. Only a job with `image` can leave it empty: then the image runs what it has inside |
| `schedule` | Five fields, as in `crontab`: minute, hour, day of the month, month, day of the week |
| `timeZone` | A name such as `America/New_York`. Without it, UTC |
| `concurrencyPolicy` | If the previous run has not ended: `forbid` waits for the next time (the default), `allow` runs both, up to 10, and `replace` stops the previous one |
| `maxRetries` | How many times it tries again after a failure, 0 to 3. It waits 10 seconds, then 20, then 30 |
| `timeoutSeconds` | Maximum time of each attempt, up to 24 hours. Without it, one hour |
| `variables` | The ones of the job, on top of the ones of the app. They are encrypted, and the API returns only their names |

`GetJobTimes` gives the next three times of a schedule, or none if it would never run. `UpdateJob` with `"paused": true` stops the schedule; you can still run the job by hand.

## See what happened

```bash
norix cron ls                # when each job runs, and how the last run ended
norix cron run JOB_ID        # run it now
norix cron history JOB_ID    # the last 100 runs
norix cron logs RUN_ID       # what a run wrote
```

A run ends well when its command ends with code 0. Otherwise it says why:

| `reason` | What it means |
|---|---|
| `exit` | It ended with another code, or it needed more memory than it has |
| `timeout` | It took too long, and Norix stopped it |
| `start` | It could not start: no free node, or the image was not found |
| `lost` | Its node left in the middle. **It is not repeated**, because it may have done its work |
| `replaced` | The next run stopped it |

A scheduled run that fails goes to your [notifications](./ops.md). One that you started by hand does not.

## What to know

- **Each time runs once**, also with several copies of the panel and when the one in charge dies at that moment. If the panel was off, it runs once when it comes back, and not once for each time that passed.
- **When the clock changes**, a fixed hour still runs once. If 2:30 does not exist that night, it runs at 3:30. If it comes twice, the first time. "Every hour" follows real time.
- It starts a few seconds after its time.
- A job of an app that is built from Git runs on a node that has the app, because the image is there. Deploy the app once before.
- An app with a limit of internet access gives the same limit to its jobs, which start one second later.
- Norix keeps the last 64 KiB of what each attempt writes, and the last 100 runs. The container is deleted when it ends.
- A job counts as one app in the limits of the team.
- Update the agents too. With an older one, the run fails and says it.
