# Troubleshooting

## Quick table

| Symptom | Likely cause | What to do |
|---|---|---|
| Deploy / DeployFromGit fails with `no online node with Docker or containerd` | Agents connected but no runtime socket | Install Docker on a worker; restart agent; Nodes → Docker = yes |
| A delete says it could not reach the server | Network cut; the change may or may not have been made | Reload the page to see the real state, then try again |
| A project, environment or node cannot be deleted | It still has apps, stacks or databases | Delete them first and wait until they leave the list; empty a node first |
| Opaque “internal error” on deploy | Older CP hid scheduler reasons | Upgrade panel; check in **Nodes** that the node is not paused or being emptied, and that it has Docker |
| Node not connected | Process dead, wrong URL, firewall, or CP↔DB clock skew on `last_seen_at` | `norix-agent check`; agent logs; allow worker → CP. CP uses Postgres `NOW()` for check-ins (#236); raise `NORIX_NODE_STALE_SECS` (default 45) if needed. |
| UI version badge missing (local Vite) | `/status` not proxied | Vite must proxy `/status` |
| Agents on different versions | Partial upgrades | The page of the node → **Update**, or `norix-agent update --version …` |
| Dashboard login loop | Wrong `NORIX_WEB_ORIGIN` / cookies / HTTPS mismatch | Align public URL and CORS with how you open the UI |
| `Bind for 0.0.0.0:18xxx failed: port is already allocated` | Stale `host_port` in DB (pre-#239) or orphan `norix-*` container | Upgrade+restart CP (#239/#243): desired auto-migrates ports &lt;20000. Or Deploy the app. `docker rm -f` leftover `norix-<id>` (not `norix-mn-*`). |
| `port is already allocated` after restarting the agent or panel | Agent older than #315 ran a second container | Upgrade the agent; it adopts the running container. Do **not** `docker rm` it: that loses its writable layer. [Runbook](../runbooks/AGENT_CP_RESTART_ADOPT.md) |
| App error `duplicate containers for this replica: …` | Someone copied or started a container with the same `norix.replica_id` label | Check which one you need, then `docker rm -f` the ones listed. Norix keeps using the most recent running one and creates no more. |
| Preferred host port rejected / `already allocated` | Port outside 20000–28999 or another app holds it (#244) | Leave host port empty for auto, or pick a free port in range on Create/Edit/Deploy. |

## Check the host first (#34)

Run the read-only checks before you install. They never change the machine:

```bash
norix doctor                              # Docker, Compose v2, overlay, ports 80,443,8080, disk, RAM, KVM
norix doctor --ports 80,443,8080 --domain panel.example.com   # also checks DNS
norix --output json doctor                # machine-readable report; non-zero exit on any FAIL
scripts/install.sh preflight              # same core checks, from the installer
```

- `FAIL` stops the install. `WARN` does not: RAM, disk and KVM only limit what you can run.
- A port used by a running Norix container passes. That makes re-running the installer safe.
- Skip the installer's checks with `NORIX_SKIP_PREFLIGHT=1`. Its default ports are the ones `up` publishes on 127.0.0.1 (5432, 14000, 8088, 8443, 2019); change them with `NORIX_PREFLIGHT_PORTS`.

## Installer failures

**Docker mode (`get-norix.sh`)**

- Docker / Compose missing → installer tries `get.docker.com` unless `NORIX_SKIP_DOCKER=1`.
- Port busy → set `NORIX_HTTP_PORT` or free the port.
- Clone / DNS errors → set `NORIX_REPO` / `NORIX_REF`, or copy source to the install dir.
- CP exits immediately after upgrade → ensure `NORIX_BUILD_SECRETS_KEY` is set (64 hex chars) or (local only) `NORIX_ALLOW_INSECURE_DEV_SECRETS=1`.

**Bare mode**

- Preflight fails on memory / openssl / curl → fix host packages first ([`BARE_INSTALL.md`](../runbooks/BARE_INSTALL.md)).
- SHA256 mismatch → download matching `SHA256SUMS` for the tag; avoid `--skip-verify` in production.
- systemd not running (containers/labs) → `--supervise none`.

## Adding a node

1. Mint a key to add a node in **Nodes**.
2. Run `install-agent.sh` with `--control-plane` and `--token`.
3. If you see a **WARNING** about missing Docker/containerd sockets, adding the node still works but this node will not schedule builds/deploys until a runtime exists ([Nodes](./nodes-agents.md)).
4. Confirm **connected** in the UI.

```bash
NORIX_CONTROL_PLANE_URL=https://YOUR_CP norix-agent check
# Logs: journalctl -u norix-agent -f   or   tail -f /var/lib/norix-agent/norix-agent.log
```

**The server cannot reach the panel:** `--control-plane` has an address that this server cannot use. A panel behind a router often shows the public address of the router. If both servers are on the same private network, change **Address of this panel** in **Nodes** to the private address, and copy the command again. The installer checks the address before it installs anything, and the token stays valid.

Common failures: wrong CP URL, clock skew, firewall blocking worker → CP, expired/used key to add a node.

## Builds failing

| Signal | Check |
|---|---|
| Build never starts | ≥1 connected node with Docker/containerd; node not paused |
| Build starts then errors | Dockerfile path; Git URL reachable from the **worker**; build logs in UI |
| Git private repo | Credentials / network from the worker |
| Secrets errors | `NORIX_BUILD_SECRETS_KEY` must be set on the CP for encrypted build secrets **and** app env vars |
| Env shows `********` | Expected — values are masked in API/UI; plaintext only reaches the agent at apply time (#8) |

## Webhooks not firing

Deploy webhook: `POST /hooks/github/{token}`

1. Create it in the panel: app → **Settings** → **Deploy on push**. The panel shows when it was last used.
2. **401**: the webhook was revoked, or the **Secret** in GitHub is not the one that Norix showed. Create a new one.
   **410**: the webhook is from before 1.0.0-rc.1 and no longer works. Create a new one, and change its address and its secret in GitHub.
3. **202** with `ignored`: the push was to another branch, or it was a tag or another event.
4. **500**: `NORIX_BUILD_SECRETS_KEY` is missing or changed. See the panel log.
5. Content type must be `application/json`.

Preview webhook (`/api/webhooks/github`) requires `NORIX_GITHUB_WEBHOOK_SECRET` (503 if unset).

See [Deploying → GitHub push webhook](./deploying.md).

## DNS / TLS issues

- Panel opens on HTTP but cookies fail on HTTPS → set `NORIX_PUBLIC_URL` / `NORIX_WEB_ORIGIN` to the HTTPS URL.
- Certificate errors on panel → terminate TLS on Caddy/nginx in front of `HTTP_ADDR` ([Production TLS](./production-tls.md)).
- App hostname no cert → DNS must point at edge; ACME / proxy must be configured; wait for propagation.
- Lab Pebble CA → browsers will not trust it; use a real CA in production.

## KVM / micro-VM missing

Micro-VM isolation is **Experimental** (`NORIX_MICROVM_*`). If an app requires KVM and no node reports it:

- Error resembles `unschedulable: microvm_required but no node with KVM`.
- Ensure `/dev/kvm` exists, agent capabilities show `kvm_level ≥ 1`, and you are not in a nested VM without nested virt.
- For normal containers, leave micro-VM off and use Docker/containerd workers.

## CLI checks

```bash
norix-control-plane check
curl -sf http://127.0.0.1:8080/healthz
curl -sf http://127.0.0.1:8080/status | jq .

NORIX_CONTROL_PLANE_URL=https://YOUR_CP norix-agent check
```

## Personal access tokens (PAT) — list API (#198)

**Team & access** loads teams and SSO first; a failing `ListPersonalAccessTokens` call shows an error only in the PAT card (the rest of the page still loads).

To debug the panel directly, call Connect through the **same `/api` prefix** the Vite dev server proxies to the CP. Hitting the UI host without `/api` returns SPA HTML, not JSON.

```bash
# Session cookie from the browser, or a valid norix_pat_… token:
export NORIX_TOKEN='norix_pat_…'   # never commit real tokens

curl -sS 'http://127.0.0.1:8080/api/v1.AuthService/ListPersonalAccessTokens' \
  -H 'content-type: application/json' \
  -H 'connect-protocol-version: 1' \
  -H "authorization: Bearer $NORIX_TOKEN" \
  --data-raw '{}'
```

Expect HTTP 200 and a JSON body with a `tokens` array. `401` → missing or expired auth; `403` → role/permission; non-JSON body → wrong host/path (often missing `/api` or wrong port).

## Get help

- GitHub Issues: https://github.com/D2LE2/norix/issues  
- Security: [`SECURITY.md`](../../SECURITY.md) (private reports only)
- Status / maturity: [`ESTADO_Y_PLAN_V1.md`](../ESTADO_Y_PLAN_V1.md)
