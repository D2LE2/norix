# Scale limits

Hard caps for a single organization (#45). The defaults are the scale that Norix 1.0 supports; raise them with env vars on the panel.

| Resource | Default | Env override |
|---|---:|---|
| Nodes per organization | 32 | `NORIX_MAX_NODES_PER_ORG` |
| Projects per organization | 100 | `NORIX_MAX_PROJECTS_PER_ORG` |
| Apps per project | 100 | `NORIX_MAX_WORKLOADS_PER_PROJECT` |
| Replicas per app | 32 | `NORIX_MAX_REPLICAS` |
| Autoscaler max replicas | 8 | `NORIX_MAX_AUTOSCALER_REPLICAS` (also capped by `NORIX_MAX_REPLICAS`; see `NORIX_AUTOSCALER_MAX`) |

Per-app HPA policies and UI: [autoscaler.md](./autoscaler.md) (#49).

Creating past a cap returns an invalid-argument error that names the env var. Restart the panel after changing these variables.

## Sandboxes

| Limit | Value | Why |
|---|---:|---|
| Sandboxes on a node, by address | 4,093 | Its network is a `/20` |
| Sandboxes on a node, by memory | its memory | Memory is never promised twice; stopped and paused ones use none |
| Processors of sandboxes for each one of the node | 16 | `NORIX_SANDBOX_CPU_FACTOR` |
| Items of batches of sandboxes at the same time, in an organization | 20 | `NORIX_SANDBOX_RUNS` |
| Destinations remembered of each sandbox | 2,000 | One that scans does not fill the database |
| Copies, and volumes, of an organization | 100 and 100 | Also in the disk of the quota of the team |
| Requests in a minute of one token to create, destroy or `ExecSandbox` | 120 | `StreamExecSandbox`, which the CLI and the SDKs use, does not count |

CI proves them in each change: 50 sandboxes from a template at the same time on one node ([results](./load-tests.md#sandboxes)), and 5,000 on 20 nodes in the database, where finding the sandbox of a visit takes less than a millisecond. There is no other store for the routes, because PostgreSQL is not what limits them: the traffic of the ports passes through the panel, so its network does.

## What is tested

- Unit tests for `limits.FromEnv` / `CheckReplicas` / autoscaler clamp.
- API rejects `replica_count` above the cap on create/update.
- Norix rejects a new node when the org is at `NORIX_MAX_NODES_PER_ORG`.
- 32 nodes and 100 apps at the same time, for an hour, with simulated nodes: [results](./footprint.md#100-apps-and-32-nodes) (#679). CI repeats three minutes.

Multi-node soak and higher numbers belong to Stage 2 E2E (#37). Footprint of the binaries: [footprint.md](./footprint.md).
