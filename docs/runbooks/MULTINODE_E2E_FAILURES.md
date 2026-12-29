# When the multi-node test fails

[Español](./MULTINODE_E2E_FAILURES.es.md)

The CI job **Multi-node E2E (#37)** cannot be skipped, and the control plane is not built if it fails. It has two parts:

| Script | What it checks |
|---|---|
| `test/smoke/node-returns.sh` | An application moves when its server goes down, and the old copy is removed when that server returns |
| `test/multinode/smoke.sh` | Two replicas start on two servers. One server is drained, another is killed, and both replicas end on the third |

When a check fails, the log ends with `error:`, the state of the replicas and the last lines of each program. Start there.

| Message | Usual cause | Where to look |
|---|---|---|
| `expected online nodes named agent-1…` | The agent does not start (`GLIBC_… not found`) or its token is not valid | Log of the agents. The image must have the same glibc as the machine that builds the agent, or a newer one |
| `agent-1 does not reach agent-2` | WireGuard did not start, or there is no handshake | `nodes.network_last_error`, and `docker exec norix-mn-agent-1 wg show` with `NORIX_MN_KEEP=1` |
| `Deploy` | The scheduler finds no server | The error says why. Look at `scheduler.go`, and at the memory of the machine |
| `two replicas on two servers: got '2 1'` | Both went to the same server | Scoring in `scheduler.Score` |
| `two replicas on two servers: got '0 0'` | The agent could not create the containers | Log of the agents: usually the download of the image |
| `timed out waiting for node … offline` | The control plane does not notice a dead agent | `internal/ops/alerts.go` |
| `both replicas on agent-3` | A replica stayed on a server that does not work | `RescheduleOrphanReplicas` in `schedule.go`, and the table `replica_leftovers` |
| `Could not resolve host`, `toomanyrequests` | The network or the registry | Run the job again. If it repeats, it is not the network |

## Run it on your machine

```bash
test/multinode/smoke.sh
NORIX_MN_KEEP=1 test/multinode/smoke.sh   # leaves everything running, to look at it
```

It uses port 18080 and only removes the containers that it creates. All the agents use the Docker of your machine, so this test does not show problems between two real machines: for that, use [`BETA1_3NODE_INSTALL.md`](./BETA1_3NODE_INSTALL.md).
