# Application stuck in `deleting` or `orphaned`

[Español](./STUCK_DELETING.es.md)

Norix removes an application from the list only when its node confirms that the container is gone. If it stays, something has not confirmed yet.

| What you see | Cause | What to do |
|---|---|---|
| `deleting` for a few seconds | Normal | Wait |
| `deleting` for up to 2 minutes, application with a domain | The proxy has not confirmed that the route is gone | Wait: after 2 minutes the purge goes on without it. Then check Caddy |
| `deleting` with an error message | Docker refuses to stop or remove the container | Fix the cause on the node. The agent retries |
| `deleting`, node online, no error | The agent does not report | `journalctl -u norix-agent` on the node |
| `orphaned` | The node is offline. It can also be the node where the application was before it moved | See below |

## `orphaned`

The node has been offline for longer than `NORIX_DELETE_ORPHAN_AFTER` (default `5m`, set on the control plane).

1. **If the node can come back, bring it back.** The agent receives the pending delete, removes the container and the row goes away. Nothing else is needed.
2. **If the node is lost**, open the application and choose **Delete anyway**, or call the API:

   ```bash
   curl -X POST "$NORIX_URL/api/v1.WorkloadService/DeleteWorkload" \
     -H "Authorization: Bearer $NORIX_TOKEN" -H 'Content-Type: application/json' \
     -d '{"id":"<application id>","force":true}'
   ```

   The API answers `failed_precondition` when the application is not `orphaned`.

Removing the node from Norix also releases its pending deletes.

## Clean up after a forced delete

If the node starts again, the container may start with it. Norix does not remove containers it does not know: after a database restore, that would delete healthy applications. Remove it by hand, on the node:

```bash
docker ps -a --filter label=norix.workload_id=<application id>
docker rm -f <container>
```

The audit log keeps the node and the container of every forced delete (`workload.force_deleted`, field `unconfirmed_containers`).
