# Production TLS

One path from domain → DNS → certificates → panel HTTPS → app domains, for **Docker** and **bare** installs.

Norix panel listens on plain HTTP by default (`HTTP_ADDR`). Put TLS in front (the installer does it with `--panel-domain`, or use your own Caddy/nginx). Do not expose an unauthenticated admin UI on the public internet over plain HTTP.

**First-admin bootstrap (#6):** `CreateInitialAdmin` needs the [installation token](./getting-started.md#1-first-admin), and is allowed only from loopback, over HTTPS (with `X-Forwarded-Proto: https` from a proxy on the same host or in `NORIX_TRUSTED_PROXIES`), or when `NORIX_ALLOW_INSECURE_BOOTSTRAP=1`. Prefer finishing TLS (this guide) or an SSH tunnel before creating the owner account.

## 1. Choose names

| Name | Example | Purpose |
|---|---|---|
| Panel / API | `norix.example.com` | Dashboard + Connect API |
| Apps | `*.apps.example.com` or per-app hosts | App domains |

Set these in env (installer writes them):

```bash
NORIX_PUBLIC_URL=https://norix.example.com
NORIX_WEB_ORIGIN=https://norix.example.com
CORS_ALLOWED_ORIGINS=https://norix.example.com
```

Wildcard CORS (`*`) needs `NORIX_CORS_ALLOW_WILDCARD=1` — avoid in production.

## 2. DNS

| Record | Target |
|---|---|
| `norix.example.com` A/AAAA | Panel host (or load balancer) |
| App hostnames A/AAAA or CNAME | Edge host (often the same VPS, or dedicated edge nodes) |

Wait for propagation before requesting certificates.

## 3. Certificates for the panel

### Option A — the installer (Docker mode)

Point the DNS of the panel to the server, open ports **80** and **443**, then:

```bash
curl -fsSL …/get-norix.sh | bash -s -- \
  --panel-domain norix.example.com \
  --acme-email ops@example.com
```

The panel and the apps share one proxy (Caddy) and get their certificates from Let’s Encrypt. You can also run this on a server that already has Norix: it keeps your data and adds the domain.

Another certificate authority: set `NORIX_ACME_CA` to its directory URL. If its own certificate is private, put the root certificate where the `edge` container can read it, and set `NORIX_EDGE_CA_FILE` to that path.

### Option B — reverse proxy you manage

Bind the panel locally and terminate TLS on Caddy/nginx.

```bash
# control-plane.env / Compose
HTTP_ADDR=127.0.0.1:8080   # bare often uses :8000
NORIX_PUBLIC_URL=https://norix.example.com
NORIX_WEB_ORIGIN=https://norix.example.com
```

Minimal Caddy (Docker or host):

```caddy
norix.example.com {
  reverse_proxy 127.0.0.1:8080
}
```

Issue Let’s Encrypt via the proxy’s ACME (HTTP-01 on :80 or DNS-01).

### Docker mode checklist

1. Install with `get-norix.sh` (prefer `--panel-domain` + `--acme-email`).
2. Point DNS at the host; open 80/443.
3. Or put your own Caddy/nginx in front of `NORIX_HTTP_PORT` (default `8000`).
4. Open `https://norix.example.com` — cookie / CORS origins must match HTTPS.

### Bare mode checklist

1. Install `--mode bare` ([`BARE_INSTALL.md`](../runbooks/BARE_INSTALL.md)).
2. Prefer `HTTP_ADDR=127.0.0.1:8000`.
3. System Caddy/nginx → that port with a real certificate.
4. Align `NORIX_PUBLIC_URL` / `NORIX_WEB_ORIGIN` with the HTTPS URL.

## 4. Certificates for app domains

1. Create the domain in the dashboard ([Domains](./domains.md)) targeting an app.
2. Point the DNS of that name to the server where the app runs.
3. In Docker mode, the proxy asks for the certificate by itself. In bare mode, or on other servers, [start the proxy first](./domains.md#other-servers).

## 5. Verify

```bash
curl -sfI https://norix.example.com/healthz
curl -sf https://norix.example.com/status | jq .
# Browser: login on https://… (not http://) with matching NORIX_WEB_ORIGIN
```

App hostname should show a valid certificate and route to the app.

## 6. What is tested

| | CI | By hand |
|---|---|---|
| The installer opens the panel and an app over HTTPS, also after a restart of the proxy | With a test authority (Pebble) | — |
| Adding and removing a domain, without closing the others | Yes | — |
| A real certificate of Let's Encrypt, its limits and its renewal (Caddy does it) | No | [#595](https://github.com/D2LE2/norix/issues/595) |

So HTTPS is **Beta** until that test is done.

## Related

- [Domains & TLS](./domains.md)
- [Troubleshooting](./troubleshooting.md)
- [Bare install](../runbooks/BARE_INSTALL.md)
- [3-node lab / prod notes](../runbooks/BETA1_3NODE_INSTALL.md)
